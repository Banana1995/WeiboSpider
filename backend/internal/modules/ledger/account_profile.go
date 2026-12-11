package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/Banana1995/WeiboSpider/backend/internal/httpapi"
)

type accountProfileIntent struct {
	AccountID       string `json:"account_id"`
	Name            string `json:"name"`
	ExpectedVersion string `json:"expected_version"`
}

type accountArchiveIntent struct {
	AccountID       string `json:"account_id"`
	Archived        bool   `json:"archived"`
	ExpectedVersion string `json:"expected_version"`
}

// UpdateAccountName is a versioned profile write. It never touches the
// account's currency, dates, records or holdings.
func (s *Store) UpdateAccountName(ctx context.Context, key, id, name, expected string) (json.RawMessage, error) {
	name = strings.TrimSpace(name)
	if !validID(id) || !validText(name) {
		return nil, ErrOperation
	}
	version, err := positiveInteger(expected)
	if err != nil {
		return nil, ErrOperation
	}
	return s.accountReceipt(ctx, key, "account_profile", accountProfileIntent{id, name, expected}, func(tx *sql.Tx) (any, int64, error) {
		info, err := readAccountInfo(ctx, tx, id)
		if err != nil {
			return nil, 0, err
		}
		if info.Version != version {
			return nil, 0, ErrVersion
		}
		_, stamp, err := s.cutoff()
		if err != nil {
			return nil, 0, err
		}
		next := publicAccount(info)
		next.Name = name
		next.Version = strconv.FormatInt(version+1, 10)
		auditID, err := appendAudit(ctx, tx, key, "replace", "account", id, id, version+1, stamp, "human", publicAccount(info), next, nil)
		if err != nil {
			return nil, 0, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE accounts SET name=?,version=? WHERE id=? AND version=?`, name, version+1, id, version)
		if err != nil {
			return nil, 0, constraintError(err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return nil, 0, err
		}
		if changed != 1 {
			return nil, 0, ErrVersion
		}
		return next, auditID, nil
	})
}

// SetAccountArchived toggles an account's soft-archive flag without altering
// its records, holdings, or portfolio memberships.
func (s *Store) SetAccountArchived(ctx context.Context, key, id string, archived bool, expected string) (json.RawMessage, error) {
	if !validID(id) {
		return nil, ErrOperation
	}
	version, err := positiveInteger(expected)
	if err != nil {
		return nil, ErrOperation
	}
	return s.accountReceipt(ctx, key, "account_profile", accountArchiveIntent{id, archived, expected}, func(tx *sql.Tx) (any, int64, error) {
		info, err := readAccountInfo(ctx, tx, id)
		if err != nil {
			return nil, 0, err
		}
		if info.Version != version {
			return nil, 0, ErrVersion
		}
		if info.Archived == archived {
			return nil, 0, ErrOperation
		}
		_, stamp, err := s.cutoff()
		if err != nil {
			return nil, 0, err
		}
		archivedAt := ""
		if archived {
			archivedAt = stamp
		}
		next := publicAccount(info)
		next.Archived = archived
		next.ArchivedAt = archivedAt
		next.Version = strconv.FormatInt(version+1, 10)
		auditID, err := appendAudit(ctx, tx, key, "replace", "account", id, id, version+1, stamp, "human", publicAccount(info), next, map[string]any{"archived": archived})
		if err != nil {
			return nil, 0, err
		}
		if archived {
			if _, err := tx.ExecContext(ctx, `INSERT INTO account_archives(account_id,archived_at) VALUES(?,?)`, id, archivedAt); err != nil {
				return nil, 0, constraintError(err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `DELETE FROM account_archives WHERE account_id=?`, id); err != nil {
				return nil, 0, constraintError(err)
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE accounts SET version=? WHERE id=? AND version=?`, version+1, id, version)
		if err != nil {
			return nil, 0, constraintError(err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return nil, 0, err
		}
		if changed != 1 {
			return nil, 0, ErrVersion
		}
		return next, auditID, nil
	})
}

func (h Handler) accountName(w http.ResponseWriter, r *http.Request, key string) {
	input, ok := body[struct {
		Name            string   `json:"name"`
		Currency        Currency `json:"currency"`
		Archived        *bool    `json:"archived"`
		ExpectedVersion string   `json:"expected_version"`
		Reason          string   `json:"reason"`
	}](w, r)
	if !ok {
		return
	}
	mutations := 0
	if input.Name != "" {
		mutations++
	}
	if input.Currency != "" {
		mutations++
	}
	if input.Archived != nil {
		mutations++
	}
	if mutations != 1 {
		h.fail(w, r, ErrOperation)
		return
	}
	if input.Currency != "" {
		h.switchCurrency(w, r, key, r.PathValue("id"), input.Currency, input.ExpectedVersion, input.Reason)
		return
	}
	if input.Archived != nil {
		result, err := h.Store.SetAccountArchived(r.Context(), key, r.PathValue("id"), *input.Archived, input.ExpectedVersion)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		httpapi.Write(w, 200, result)
		return
	}
	result, err := h.Store.UpdateAccountName(r.Context(), key, r.PathValue("id"), input.Name, input.ExpectedVersion)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpapi.Write(w, 200, result)
}
