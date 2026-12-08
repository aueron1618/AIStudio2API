package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type failedExportLedger struct {
	RequestLedger
	partial bool
}

func (ledger failedExportLedger) ExportRecords(_ context.Context, _ UsageRecordQuery, w io.Writer) error {
	if ledger.partial {
		_, _ = io.WriteString(w, "partial csv")
	}
	return errors.New("ledger unavailable")
}

func TestUsageExportFailure(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/usage/records.csv?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z", nil)
	s := &server{config: Config{Ledger: failedExportLedger{}}}
	w := httptest.NewRecorder()
	s.handleUsageExport(w, r)
	if w.Code != http.StatusInternalServerError || w.Header().Get("Content-Disposition") != "" || !strings.Contains(w.Body.String(), `"usage_records_failed"`) {
		t.Errorf("early failure returned %d, %v, %q", w.Code, w.Header(), w.Body)
	}
	s.config.Ledger = failedExportLedger{partial: true}
	w = httptest.NewRecorder()
	defer func() {
		if got := recover(); got != http.ErrAbortHandler || w.Body.String() != "partial csv" {
			t.Errorf("partial download was not aborted cleanly: panic=%v body=%q", got, w.Body)
		}
	}()
	s.handleUsageExport(w, r)
}
