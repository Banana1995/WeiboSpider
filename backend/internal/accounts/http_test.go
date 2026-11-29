package accounts

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOwnerGateAcceptsMachineTokenWithoutSession(t *testing.T) {
	ctx := t.Context()
	s, e := Open(ctx, t.TempDir())
	require.NoError(t, e)
	defer s.Close()
	h := NewHTTP(s, true).WithMachine("machine-token")

	req := httptest.NewRequest("GET", Prefix+"owner", nil)
	req.Header.Set("X-Site-Machine", "machine-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)

	// A wrong token and an anonymous request still need a session.
	for _, value := range []string{"", "wrong"} {
		req := httptest.NewRequest("GET", Prefix+"owner", nil)
		if value != "" {
			req.Header.Set("X-Site-Machine", value)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, 401, rec.Code)
	}
}
