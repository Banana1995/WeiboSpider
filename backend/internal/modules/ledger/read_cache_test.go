package ledger

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecodeReceiptFastPathAndCorruptionDetection(t *testing.T) {
	type sample struct {
		ID   string `json:"id"`
		Note string `json:"note"`
		Flag bool   `json:"flag"`
	}
	// Canonical Go-marshaled JSON hits fast path.
	raw, err := json.Marshal(sample{ID: "a", Note: "plain", Flag: true})
	require.NoError(t, err)
	var out sample
	require.NoError(t, decodeReceipt(string(raw), &out))
	require.Equal(t, sample{ID: "a", Note: "plain", Flag: true}, out)

	// HTML characters unescaped by SQLite JSON still succeed via canonical fallback.
	var htmlOut sample
	require.NoError(t, decodeReceipt(`{"id":"a","note":"x < y & z > 0","flag":false}`, &htmlOut))
	require.Equal(t, "x < y & z > 0", htmlOut.Note)

	// Corruption cases must still fail closed.
	for _, bad := range []string{
		`{"id":"a","note":"plain","flag":true,"extra":1}`,
		`{"id":"a","id":"a","note":"plain","flag":true}`,
		`{"id":"a","note":"plain"}`,
		`{"ID":"a","note":"plain","flag":true}`,
	} {
		var dst sample
		require.ErrorIs(t, decodeReceipt(bad, &dst), ErrCorrupt, bad)
	}
}

func TestLedgerReadCacheInvalidatesOnWriteAndOutOfBandCorruption(t *testing.T) {
	f := reportedFixture(t)
	m := Money(10000)
	_, err := f.store.WriteAccountRecord(t.Context(), "create-1", AccountRecordCommand{
		Action: CreateOperation, AccountID: "a", ID: "manual-1",
		Entry: &AccountEntry{Kind: "asset", Date: "2024-01-02", TotalAssets: &m, Note: "init"},
	})
	require.NoError(t, err)

	// Warm caches via HTTP reads.
	b1, err := f.store.AnalysisBasis(t.Context(), "a", "", "", 0)
	require.NoError(t, err)
	require.Len(t, b1.Points, 1)
	s1, err := f.store.EffectiveSummary(t.Context(), "a")
	require.NoError(t, err)
	require.Equal(t, 1, s1.RowCount)

	// Second read hits cache and returns identical data.
	b2, err := f.store.AnalysisBasis(t.Context(), "a", "", "", 0)
	require.NoError(t, err)
	require.Equal(t, b1.Revision, b2.Revision)

	// Normal write advances SQLite ChangeVersion and invalidates cache.
	m2 := Money(12500)
	_, err = f.store.WriteAccountRecord(t.Context(), "create-2", AccountRecordCommand{
		Action: CreateOperation, AccountID: "a", ID: "manual-2",
		Entry: &AccountEntry{Kind: "asset", Date: "2024-02-02", TotalAssets: &m2, Note: "next"},
	})
	require.NoError(t, err)
	b3, err := f.store.AnalysisBasis(t.Context(), "a", "", "", 0)
	require.NoError(t, err)
	require.Len(t, b3.Points, 2)
	require.NotEqual(t, b1.Revision, b3.Revision)

	// Out-of-band SQL corruption must also invalidate cache and fail closed.
	allowAuditCorruption(t, f.store.db)
	_, err = f.store.db.ExecContext(t.Context(), `UPDATE account_records SET total_assets_minor=99999 WHERE id='manual-1'`)
	require.NoError(t, err)
	_, err = f.store.AnalysisBasis(t.Context(), "a", "", "", 0)
	require.ErrorIs(t, err, ErrCorrupt)
	_, err = f.store.EffectiveSummary(t.Context(), "a")
	require.ErrorIs(t, err, ErrCorrupt)
}

func TestConditionalETagStockQuotesAndIncludeChangesParam(t *testing.T) {
	f := reportedFixture(t)
	m := Money(50000)
	_, err := f.store.WriteAccountRecord(t.Context(), "rec-1", AccountRecordCommand{
		Action: CreateOperation, AccountID: "a", ID: "manual-1",
		Entry: &AccountEntry{Kind: "asset", Date: "2024-01-02", TotalAssets: &m, Note: "init"},
	})
	require.NoError(t, err)

	// GET analysis-basis with include_changes=0 omits changes while default includes them.
	reqDefault := httptest.NewRequest(http.MethodGet, ledgerPrefix+"/accounts/a/analysis-basis", nil)
	recDefault := httptest.NewRecorder()
	f.mux.ServeHTTP(recDefault, reqDefault)
	require.Equal(t, http.StatusOK, recDefault.Code)
	etag := recDefault.Header().Get("ETag")
	require.NotEmpty(t, etag)
	var fullBasis AnalysisBasis
	require.NoError(t, json.Unmarshal(recDefault.Body.Bytes(), &fullBasis))
	require.NotEmpty(t, fullBasis.Changes)

	// Matching If-None-Match returns 304 with empty body.
	req304 := httptest.NewRequest(http.MethodGet, ledgerPrefix+"/accounts/a/analysis-basis", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	f.mux.ServeHTTP(rec304, req304)
	require.Equal(t, http.StatusNotModified, rec304.Code)
	require.Empty(t, rec304.Body.Bytes())
	require.Equal(t, etag, rec304.Header().Get("ETag"))

	// include_changes=0 returns empty changes array and distinct ETag.
	reqSlim := httptest.NewRequest(http.MethodGet, ledgerPrefix+"/accounts/a/analysis-basis?include_changes=0", nil)
	recSlim := httptest.NewRecorder()
	f.mux.ServeHTTP(recSlim, reqSlim)
	require.Equal(t, http.StatusOK, recSlim.Code)
	var slimBasis AnalysisBasis
	require.NoError(t, json.Unmarshal(recSlim.Body.Bytes(), &slimBasis))
	require.Empty(t, slimBasis.Changes)
	require.Equal(t, fullBasis.Revision, slimBasis.Revision)

	// Lightweight stock-book/quotes endpoint supports ETag/304 and returns no entries/closed.
	reqQuotes := httptest.NewRequest(http.MethodGet, ledgerPrefix+"/accounts/a/stock-book/quotes", nil)
	recQuotes := httptest.NewRecorder()
	f.mux.ServeHTTP(recQuotes, reqQuotes)
	require.Equal(t, http.StatusOK, recQuotes.Code)
	qETag := recQuotes.Header().Get("ETag")
	require.NotEmpty(t, qETag)
	var rawMap map[string]any
	require.NoError(t, json.Unmarshal(recQuotes.Body.Bytes(), &rawMap))
	require.NotContains(t, rawMap, "entries")
	require.NotContains(t, rawMap, "closed")
	require.Equal(t, "a", rawMap["account_id"])

	reqQuotes304 := httptest.NewRequest(http.MethodGet, ledgerPrefix+"/accounts/a/stock-book/quotes", nil)
	reqQuotes304.Header.Set("If-None-Match", qETag)
	recQuotes304 := httptest.NewRecorder()
	f.mux.ServeHTTP(recQuotes304, reqQuotes304)
	require.Equal(t, http.StatusNotModified, recQuotes304.Code)
	require.Empty(t, recQuotes304.Body.Bytes())
}
