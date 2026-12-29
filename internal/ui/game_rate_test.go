package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"modavd/internal/emu"
	"modavd/internal/logx"
)

type rateReader struct{ backend }

func (rateReader) GameRate(ctx context.Context, i int) (emu.GameRate, error) {
	return emu.GameRate{Index: i, State: "disabled", ActiveHz: 165}, nil
}

func TestGameRateStatus(t *testing.T) {
	s := &server{port: 12345, token: "test", mgr: rateReader{}, log: logx.Nop(), hub: newHub(), jobCtx: t.Context()}
	s.routes()
	for _, tok := range []string{"bad", "test"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:12345/api/instances/3/game-rate", nil)
		req.Header.Set("Origin", "http://127.0.0.1:12345")
		req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: tok})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if tok != "test" {
			if w.Code != http.StatusUnauthorized {
				t.Fatal(w.Code)
			}
			continue
		}
		var res emu.GameRate
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Index != 3 || res.State != "disabled" || res.ActiveHz != 165 {
			t.Fatal(w.Code, res)
		}
	}
}
