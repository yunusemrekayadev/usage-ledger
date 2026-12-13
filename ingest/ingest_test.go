package ingest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEventTimeAndMonthBoundaries(t *testing.T) {
	event := Event{Account: "northstar", EventID: "cf717855-54c1-474d-a671-3e24f5887874", Meter: "api", Quantity: 250}
	event.OccurredAt, _ = time.Parse(time.RFC3339Nano, "2026-12-01T02:59:59.9999999+03:00")
	got, err := event.Normalize(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || got.OccurredAt.Format(time.RFC3339Nano) != "2026-11-30T23:59:59.999999Z" {
		t.Fatalf("unexpected normalized timestamp: %v %v", got.OccurredAt, err)
	}
	if _, err := event.Normalize(event.OccurredAt.Add(-6 * time.Minute)); err == nil {
		t.Fatal("accepted a future timestamp")
	}
	start, end, err := Window("2028-02")
	if err != nil || end.Sub(start) != 29*24*time.Hour {
		t.Fatalf("unexpected leap month %v %v %v", start, end, err)
	}
	for _, input := range []string{"2026-13", "2026-2", "1999-01", "2026-01-05"} {
		if _, _, err := Window(input); err == nil {
			t.Errorf("accepted invalid month %q", input)
		}
	}
}

func TestRejectMalformedAndCrossOriginRequests(t *testing.T) {
	handler := (Store{}).Handler(http.NotFoundHandler())
	for _, test := range []struct{ body, site string }{
		{`{"unknown":true}`, ""},
		{`{}`, ""},
		{`{}{}`, ""},
		{strings.Repeat(" ", 5000), ""},
		{`{}`, "cross-site"},
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(test.body))
		expected := 400
		if test.site != "" {
			request.Header.Set("Sec-Fetch-Site", test.site)
			expected = 403
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != expected || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("expected HTTP %d, got %d", expected, response.Code)
		}
	}
}

func TestConcurrentIngestAndReplayAgainstPostgres(t *testing.T) {
	if os.Getenv("LEDGER_INTEGRATION") != "1" {
		t.Skip("use the Compose verification service")
	}
	pool, err := pgxpool.New(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	var key [16]byte
	_, _ = rand.Read(key[:])
	token := hex.EncodeToString(key[:])
	id := token[:8] + "-" + token[8:12] + "-" + token[12:16] + "-" + token[16:20] + "-" + token[20:]
	event := `{"account":"harbor","event_id":"` + id + `","meter":"api","quantity":7,"occurred_at":"2002-02-04T11:44:19+03:00"}`
	handler := (Store{DB: pool}).Handler(http.NotFoundHandler())
	call := func(path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 10)
	for range 10 {
		go func() {
			<-start
			results <- call("/api/events", event)
		}()
	}
	close(start)
	var accepted int
	for range 10 {
		result := <-results
		var receipt Receipt
		err := json.NewDecoder(result.Body).Decode(&receipt)
		if err != nil || receipt.EventID != id || receipt.Bucket != "2002-02-04T08:00:00Z" {
			t.Fatalf("unexpected receipt %v %v", receipt, err)
		}
		switch result.Code {
		case 202:
			accepted++
			if receipt.State != "accepted" {
				t.Fatal(receipt)
			}
		case 200:
			if receipt.State != "duplicate" {
				t.Fatal(receipt)
			}
		default:
			t.Fatalf("HTTP %d", result.Code)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted the same event %d times", accepted)
	}

	changed := strings.Replace(event, `"quantity":7`, `"quantity":8`, 1)
	if result := call("/api/events", changed); result.Code != 409 {
		t.Fatalf("expected conflict HTTP 409, got %d", result.Code)
	}
	unknown := strings.Replace(event, `"meter":"api"`, `"meter":"other"`, 1)
	unknown = strings.Replace(unknown, "harbor", "northstar", 1)
	if result := call("/api/events", unknown); result.Code != 404 {
		t.Fatalf("expected unknown meter HTTP 404, got %d", result.Code)
	}
	result := call("/api/replay", `{"account":"harbor","period":"2002-02"}`)
	if result.Code != 202 || !strings.Contains(result.Body.String(), `"hours_queued":1`) {
		t.Fatalf("unexpected replay %d %s", result.Code, result.Body.String())
	}
	check, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, err = pool.Exec(check, "UPDATE usage_event SET quantity = 8 WHERE account = 'harbor' AND event_id = $1", id); err == nil {
		t.Fatal("writer can change immutable usage")
	}
	var count int
	err = pool.QueryRow(check, "SELECT count(*) FROM usage_event WHERE account = 'harbor' AND event_id = $1", id).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("ledger stored %d events: %v", count, err)
	}
}
