package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/Banana1995/WeiboSpider/backend/internal/database"
	"github.com/Banana1995/WeiboSpider/backend/internal/httpapi"
	"github.com/Banana1995/WeiboSpider/backend/internal/modules/ledger"
	"github.com/Banana1995/WeiboSpider/backend/internal/modules/liquor"
	"github.com/Banana1995/WeiboSpider/backend/internal/modules/options"
	"github.com/Banana1995/WeiboSpider/backend/internal/modules/tax"
)

type Application struct {
	site              *siteRouter
	Handler           http.Handler
	db                *database.DB
	ledgerDB          *database.DB
	taxStore          *tax.Store
	optionsStore      *options.Store
	optionsScanner    *options.Scanner
	source            *liquor.SinaSource
	worker            *liquor.Worker
	ledgerWorker      *ledger.WeeklyWorker
	benchmarkWorker   *ledger.BenchmarkWorker
	dividendWorker    *ledger.DividendWorker
	stockMarketWorker *ledger.StockMarketWorker
}

func openWorkspace(ctx context.Context, cfg Config, logger *slog.Logger, personal bool) (*Application, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	source, err := liquor.NewSinaSource(cfg.SourceURL, cfg.RequestInterval)
	if err != nil {
		return nil, err
	}
	db, err := database.Open(ctx, cfg.DataDir, "liquor")
	if err != nil {
		source.Close()
		return nil, err
	}
	application := &Application{db: db, source: source}
	store, err := liquor.NewStore(ctx, db)
	if err != nil {
		return nil, errors.Join(err, application.Close())
	}
	if err := store.Recover(ctx, time.Now()); err != nil {
		return nil, errors.Join(err, application.Close())
	}
	application.worker = liquor.NewWorker(store, source, liquor.WorkerConfig{
		Now: time.Now, Logger: logger, Timeout: cfg.SyncTimeout, AutoSync: cfg.AutoSync,
	})
	mux := http.NewServeMux()
	liquor.Handler{Store: store, Worker: application.worker, Logger: logger}.Register(mux)
	application.taxStore, err = tax.Open(ctx, cfg.DataDir)
	if err != nil {
		return nil, errors.Join(err, application.Close())
	}
	tax.Handler{Store: application.taxStore, Names: tax.NewNamesClient(), AdminKey: cfg.TaxAdminKey, Personal: personal}.Register(mux)
	if cfg.OptionsEnabled {
		application.optionsStore, err = options.Open(ctx, cfg.DataDir, cfg.OptionsLimits)
		if err != nil {
			return nil, errors.Join(err, application.Close())
		}
		provider, providerErr := options.NewHTTPProvider(cfg.OptionsQuotesURL)
		if providerErr != nil {
			return nil, errors.Join(providerErr, application.Close())
		}
		application.optionsScanner = options.NewScanner(ctx, application.optionsStore, provider)
		options.Handler{Store: application.optionsStore, Scanner: application.optionsScanner, Provider: provider}.Register(mux)
	}
	if cfg.LedgerEnabled {
		application.ledgerDB, err = ledger.Open(ctx, cfg.DataDir)
		if err != nil {
			return nil, errors.Join(err, application.Close())
		}
		ledgerMux := http.NewServeMux()
		ledgerStore, quotes, fx := ledger.NewStore(application.ledgerDB, nil), ledger.NewTencentQuotes(), ledger.NewTencentFX()
		benchmark := ledger.NewStoredBenchmarks(application.ledgerDB)
		application.benchmarkWorker = ledger.NewBenchmarkWorker(benchmark, ledger.NewBenchmarkService(), logger)
		application.ledgerWorker, err = ledger.NewWeeklyWorker(ledgerStore, quotes, fx, ledger.WeeklyConfig{Enabled: cfg.LedgerWeeklyEnabled, Time: cfg.LedgerWeeklyTime}, logger)
		if err != nil {
			return nil, errors.Join(err, application.Close())
		}
		application.dividendWorker = ledger.NewDividendWorker(ledgerStore, ledger.NewPublicDividends(), fx, logger)
		application.stockMarketWorker = ledger.NewStockMarketWorker(ledgerStore, quotes, fx, logger)
		ledger.Handler{Store: ledgerStore, Logger: logger, FX: fx, Quotes: quotes, InstrumentSearch: quotes, Benchmark: benchmark, BenchmarkStatus: benchmark, Weekly: application.ledgerWorker, Dividends: application.dividendWorker}.Register(ledgerMux)
		if cfg.LedgerMCPEnabled {
			ledgerMux.Handle(ledger.MCPPath, ledger.NewMCPHandler(ledger.MCPService{Store: ledgerStore, Instruments: quotes, Dividends: application.dividendWorker, FX: fx}, logger))
		}
		ledgerMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			httpapi.Fail(w, http.StatusNotFound, "not_found", "route not found")
		})
		mux.Handle("/api/platform/ledger", ledgerMux)
		mux.Handle("/api/platform/ledger/", ledgerMux)
	}
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if httpapi.ReadMethod(w, r) {
			httpapi.Write(w, http.StatusOK, struct {
				Status string `json:"status"`
			}{Status: "ok"})
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpapi.Fail(w, http.StatusNotFound, "not_found", "route not found")
	})
	application.Handler = mux
	return application, nil
}

// Serve owns the listener. Call Close after Serve returns to release storage.
func (a *Application) Serve(ctx context.Context, listener net.Listener) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	server := &http.Server{
		Handler: a.Handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return runCtx },
	}
	webDone := make(chan error, 1)
	workerDone := make(chan error, 1)
	ledgerDone := make(chan error, 1)
	benchmarkDone := make(chan error, 1)
	dividendDone := make(chan error, 1)
	marketDone := make(chan error, 1)
	go func() {
		if a.stockMarketWorker != nil {
			marketDone <- a.stockMarketWorker.Run(runCtx)
		} else {
			marketDone <- nil
		}
	}()
	go func() {
		if a.dividendWorker != nil {
			dividendDone <- a.dividendWorker.Run(runCtx)
		} else {
			<-runCtx.Done()
			dividendDone <- nil
		}
	}()
	go func() { webDone <- server.Serve(listener) }()
	go func() { workerDone <- a.worker.Run(runCtx) }()
	go func() {
		if a.ledgerWorker != nil {
			ledgerDone <- a.ledgerWorker.Run(runCtx)
		} else {
			<-runCtx.Done()
			ledgerDone <- nil
		}
	}()
	go func() {
		if a.benchmarkWorker != nil {
			benchmarkDone <- a.benchmarkWorker.Run(runCtx)
		} else {
			<-runCtx.Done()
			benchmarkDone <- nil
		}
	}()

	var webErr, workerErr, ledgerErr, benchmarkErr error
	webFinished, workerFinished, ledgerFinished, benchmarkFinished := false, false, false, false
	select {
	case <-ctx.Done():
	case webErr = <-webDone:
		webFinished = true
	case workerErr = <-workerDone:
		workerFinished = true
	case ledgerErr = <-ledgerDone:
		ledgerFinished = true
	case benchmarkErr = <-benchmarkDone:
		benchmarkFinished = true
	}
	cancel()
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	shutdownErr := server.Shutdown(cleanup)
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, server.Close())
	}
	if !webFinished {
		webErr = <-webDone
	}
	if !workerFinished {
		workerErr = <-workerDone
	}
	if !ledgerFinished {
		ledgerErr = <-ledgerDone
	}
	if !benchmarkFinished {
		benchmarkErr = <-benchmarkDone
	}
	dividendErr := <-dividendDone
	marketErr := <-marketDone
	if errors.Is(webErr, http.ErrServerClosed) {
		webErr = nil
	}
	return errors.Join(webErr, workerErr, ledgerErr, benchmarkErr, dividendErr, marketErr, shutdownErr)
}

func (a *Application) Close() error {
	a.source.Close()
	var err error
	if a.site != nil {
		err = a.site.close()
	}
	if a.optionsScanner != nil {
		a.optionsScanner.Close()
	}
	if a.optionsStore != nil {
		err = errors.Join(err, a.optionsStore.Close())
	}
	if a.taxStore != nil {
		err = errors.Join(err, a.taxStore.Close())
	}
	if a.ledgerDB != nil {
		err = errors.Join(err, a.ledgerDB.Close())
	}
	if a.db != nil {
		err = errors.Join(err, a.db.Close())
	}
	if err != nil {
		return fmt.Errorf("close application: %w", err)
	}
	return nil
}
