package requestdb

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/api"
)

const maskedFixtureKey = "\u2022\u2022\u2022\u2022test"

func TestSearchAccountingSurvivesRollupRebuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "search.db")
	logger := func(level, message string, attrs ...any) {
		if level == "ERROR" || level == "WARN" {
			t.Errorf("%s %s %v", level, message, attrs)
		}
	}
	store, err := Open(path, logger)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-24 * time.Hour).Truncate(time.Hour)
	row := Row{ID: "searched", Time: at, Model: "flash", Searched: true, HasBreakdown: true, InputAudioTokens: 2, OutputImageCount: 3, AudioSeconds: 4, AudioVideoSeconds: 5}
	store.Record(row)
	store.Record(row)
	store.Record(Row{ID: "plain", Time: at, Model: "flash"})
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for round := range 2 {
		store, err = Open(path, logger)
		if err != nil {
			t.Fatal(err)
		}
		day, end := localDay(at.UnixMilli())
		for _, source := range []source{fromRequests, fromHours, fromDays} {
			var requests, searches int64
			var inputAudio, outputImages, audio, audioVideo int64
			err := store.scan(t.Context(), segment{from: day, to: end, source: source}, nil, func(value *entry) {
				requests += value.requests
				searches += value.searches
				inputAudio += value.inputAudioTokens
				outputImages += value.outputImageCount
				audio += value.audioSeconds
				audioVideo += value.audioVideoSeconds
			})
			if err != nil || requests != 2 || searches != 1 {
				t.Errorf("round=%d source=%d requests=%d searches=%d err=%v", round, source, requests, searches, err)
			}
			if inputAudio != 2 || outputImages != 3 || audio != 4 || audioVideo != 5 {
				t.Errorf("round=%d source=%d lost modality/live usage: audioTokens=%d images=%d audio=%d audioVideo=%d", round, source, inputAudio, outputImages, audio, audioVideo)
			}
		}
		if round == 0 {
			if _, err := store.db.Exec(`DELETE FROM hours; DELETE FROM days;`); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestLedgerUsageAndBodies 验证关闭前排队的记录落盘、当前与上一周期分开汇总、正文只保留最近条数
func TestLedgerUsageAndBodies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requests.db")
	logs := func(level, message string, attrs ...any) { t.Errorf("%s %s %v", level, message, attrs) }
	store, err := Open(path, logs)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	store.Record(Row{ID: "a", Time: now.Add(-time.Hour), Model: "flash", RequestedModel: "alias", ResponseModel: "response-model",
		State: "completed", Duration: 2 * time.Second, InputTokens: 10, CachedTokens: 4, TotalTokens: 30})
	store.Record(Row{ID: "b", Time: now.Add(-2 * time.Hour), Model: "flash", State: "failed", Status: 429, Duration: 4 * time.Second})
	store.Record(Row{ID: "c", Time: now.Add(-3 * time.Hour), Model: "pro", State: "completed", Duration: 6 * time.Second, TotalTokens: 5})
	store.Record(Row{ID: "old", Time: now.Add(-30 * time.Hour), Model: "pro", State: "completed", Duration: time.Second})
	for index := range bodyRetention + 2 {
		store.SaveBody(api.RequestBody{ID: fmt.Sprintf("body-%d", index), Time: now, Request: "in", Response: "out"})
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path, logs)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	report, err := store.Usage(context.Background(), api.UsageQuery{
		From: now.Add(-24 * time.Hour), To: now, Bucket: time.Hour, Location: time.UTC, Stack: "model",
	})
	if err != nil {
		t.Fatal(err)
	}
	totals := report.Totals
	if totals.Requests != 3 || totals.Failed != 1 || totals.RateLimited != 1 || totals.TotalTokens != 35 || report.Previous.Requests != 1 {
		t.Fatalf("totals=%+v previous=%+v", totals, report.Previous)
	}
	if len(report.Buckets) != 25 || math.Abs(totals.Duration.P95MS-6000) > 60 || totals.Duration.AvgMS != 4000 {
		t.Fatalf("buckets=%d duration=%+v", len(report.Buckets), totals.Duration)
	}
	bucketed := int64(0)
	for _, bucket := range report.Buckets {
		bucketed += bucket.Requests
	}
	models := report.Groups["model"]
	if bucketed != 3 || len(models) != 2 || models[0].Key != "flash" || models[0].Requests != 2 {
		t.Fatalf("bucketed=%d models=%+v", bucketed, models)
	}
	page, err := store.Records(context.Background(), api.UsageRecordQuery{
		From: now.Add(-24 * time.Hour), To: now, Filters: api.UsageFilters{"model": {"flash"}}, Limit: 10,
	})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if record := page.Items[0]; record.ID != "a" || record.Model != "flash" || record.RequestedModel != "alias" || record.ResponseModel != "response-model" || record.CachedTokens != 4 {
		t.Fatalf("record=%+v", record)
	}
	if record := page.Items[1]; record.ID != "b" || record.Model != "flash" || record.RequestedModel != "" || record.ResponseModel != "" {
		t.Fatalf("record=%+v", record)
	}
	if _, err := store.RequestBody(context.Background(), "body-1"); !errors.Is(err, api.ErrRequestBodyNotFound) {
		t.Fatalf("超出保留条数的正文仍存在: %v", err)
	}
	body, err := store.RequestBody(context.Background(), fmt.Sprintf("body-%d", bodyRetention+1))
	if err != nil || body.Request != "in" || body.Response != "out" {
		t.Fatalf("body=%+v err=%v", body, err)
	}
}

func TestAccountUsageSeedFromReopenedLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requests.db")
	logger := func(level, message string, attrs ...any) { t.Errorf("%s %s %v", level, message, attrs) }
	store, err := Open(path, logger)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	start := now.Add(-30 * time.Hour).Truncate(time.Hour).Add(17 * time.Minute)
	for _, row := range []Row{
		{ID: "old", Account: "a", Model: "models/m", Channel: "build", Time: start.Add(-time.Millisecond)},
		{ID: "boundary", Account: "a", Model: "models/m", Channel: "build", Time: start, TotalTokens: 17, UpstreamCalls: []api.UpstreamCall{
			{Account: "a", Channel: "playground", State: "failed", RateLimited: true}, {Account: "a", Channel: "build", State: "completed"},
		}},
		{ID: "latest", Account: "a", Model: "models/m", Channel: "build", Time: now, State: "completed"},
		{ID: "latest", Account: "a", Model: "models/m", Channel: "build", Time: now, State: "completed"},
		{ID: "other-channel", Account: "a", Model: "m", Channel: "playground", Time: start.Add(time.Hour)},
		{ID: "other-account", Account: "b", Model: "n", Channel: "build", Time: start.Add(2 * time.Hour), State: "failed"},
		{ID: "unsent", Account: "b", Model: "n", Channel: "build", Time: start, UpstreamCalls: []api.UpstreamCall{}},
		{ID: "count", Account: "b", Model: "n", Channel: "build", Time: start, Path: "/v1/messages/count_tokens"},
		{ID: "unassigned", Model: "n", Channel: "build", Time: now},
	} {
		store.Record(row)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	seed, err := store.AccountUsageSeed(t.Context(), start)
	if err != nil {
		t.Fatal(err)
	}
	want := []AccountUsageEntry{
		{Account: "a", Model: "m", Channel: "build", LastUsed: now},
		{Account: "a", Model: "m", Channel: "playground", LastUsed: start.Add(time.Hour)},
		{Account: "b", Model: "n", Channel: "build", LastUsed: start.Add(2 * time.Hour)},
	}
	if !seed.QuotaDayStart.Equal(start) || !maps.Equal(seed.QuotaDayRequests, map[string]int64{"a": 4, "b": 1}) || len(seed.Entries) != len(want) {
		t.Fatalf("unexpected seed: %+v", seed)
	}
	pairs, err := store.UsagePairs(t.Context(), api.UsageQuery{From: start, To: now.Add(time.Millisecond), Attempts: true,
		Filters: api.UsageFilters{"model": {"models/m"}, "channel": {"playground"}}})
	if err != nil || len(pairs) != 1 || pairs[0].Requests != 1 || pairs[0].Failed != 1 || pairs[0].RateLimited != 1 || pairs[0].TotalTokens != 0 {
		t.Fatalf("observed failed call or final-account token attribution lost: %+v, %v", pairs, err)
	}
	for _, entry := range want {
		if !slices.Contains(seed.Entries, entry) {
			t.Errorf("missing entry %+v in %+v", entry, seed.Entries)
		}
	}
	for _, noQuota := range []time.Time{{}, now.Add(time.Hour)} {
		seed, err := store.AccountUsageSeed(t.Context(), noQuota)
		if err != nil || len(seed.QuotaDayRequests) != 0 || len(seed.Entries) != len(want) {
			t.Errorf("without a current quota range: %+v, %v", seed, err)
		}
	}
}

func TestLedgerModelFieldsMigration(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	const model = "gemini-2.5-flash"
	const legacySchema = `CREATE TABLE requests (
 id TEXT PRIMARY KEY, time INTEGER NOT NULL, protocol TEXT NOT NULL, path TEXT NOT NULL,
 model TEXT NOT NULL, account TEXT NOT NULL, channel TEXT NOT NULL, status INTEGER NOT NULL, state TEXT NOT NULL,
 duration_ms INTEGER NOT NULL, first_event_ms INTEGER NOT NULL, queue_ms INTEGER NOT NULL,
 input_tokens INTEGER NOT NULL, reasoning_tokens INTEGER NOT NULL, reply_tokens INTEGER NOT NULL,
 total_tokens INTEGER NOT NULL, tool_calls INTEGER NOT NULL, error TEXT NOT NULL, attempts TEXT NOT NULL)`
	const legacyRollupColumns = `
 start INTEGER NOT NULL, model TEXT NOT NULL, account TEXT NOT NULL, channel TEXT NOT NULL, protocol TEXT NOT NULL,
 state TEXT NOT NULL, status INTEGER NOT NULL, requests INTEGER NOT NULL,
 input_tokens INTEGER NOT NULL, reasoning_tokens INTEGER NOT NULL, reply_tokens INTEGER NOT NULL, total_tokens INTEGER NOT NULL,
 duration_ms INTEGER NOT NULL, first_event_ms INTEGER NOT NULL, first_events INTEGER NOT NULL, queue_ms INTEGER NOT NULL,
 duration_hist BLOB NOT NULL, first_event_hist BLOB NOT NULL, last_time INTEGER NOT NULL, cached_tokens INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY (start, model, account, channel, protocol, state, status)`
	for _, tc := range []struct {
		name, columns string
		cached        bool
	}{
		{"legacy", "", false}, {"requested_only", "requested_model", false}, {"response_only", "response_model", false},
		{"fork", "requested_model,response_model", true}, {"base", "", true}, {"upstream", "api_key,upstream_calls", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "requests.db")
			db, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(path))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(legacySchema); err != nil {
				t.Fatal(err)
			}
			for _, column := range strings.FieldsFunc(tc.columns, func(r rune) bool { return r == ',' }) {
				if _, err := db.Exec(`ALTER TABLE requests ADD COLUMN ` + column + ` TEXT NOT NULL DEFAULT ''`); err != nil {
					t.Fatal(err)
				}
			}
			if tc.cached {
				if _, err := db.Exec(`ALTER TABLE requests ADD COLUMN cached_tokens INTEGER NOT NULL DEFAULT 0`); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now().UTC().Truncate(time.Hour).Add(-30 * time.Minute)
			for _, table := range rollupTables {
				oldColumns := legacyRollupColumns
				if tc.name == "upstream" {
					oldColumns = rollupColumns
				}
				if _, err := db.Exec(`CREATE TABLE ` + table + ` (` + oldColumns + `) WITHOUT ROWID`); err != nil {
					t.Fatal(err)
				}
				if tc.name == "upstream" {
					continue
				}
				start := now.Truncate(time.Hour)
				if table == "days" {
					start = now.Truncate(24 * time.Hour)
				}
				if _, err := db.Exec(`INSERT INTO `+table+` VALUES (?,?, 'account','build','openai-chat','completed',200,
 1,10,10,30,40,100,20,1,0,X'',X'',?,0)`, start.UnixMilli(), model, now.UnixMilli()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec(`INSERT INTO requests (
 id, time, protocol, path, model, account, channel, status, state,
 duration_ms, first_event_ms, queue_ms, input_tokens, reasoning_tokens, reply_tokens, total_tokens, tool_calls, error, attempts)
 VALUES ('old',?,'openai-chat','/v1/chat/completions',?,'account','build',200,'completed',100,20,0,10,10,30,40,0,'','[]')`, now.UnixMilli(), model); err != nil {
				t.Fatal(err)
			}
			var oldKey, oldRequested, oldResponse string
			oldRate, oldCallCount := 400.0, int64(1)
			switch tc.name {
			case "upstream":
				oldKey = "\u2022\u2022\u2022\u2022prev"
				oldRate, oldCallCount = 500, 2
				if _, err := db.Exec(`ALTER TABLE requests ADD COLUMN reply_tool INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN reply_tool_calls INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN reply_tool_continuations INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN last_output_ms INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN first_output_tokens INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN output_chunks INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN reasoning_chunks INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN max_chunk_gap_ms INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE requests ADD COLUMN non_stream INTEGER NOT NULL DEFAULT 0;
 UPDATE requests SET api_key = ?, upstream_calls = ?, reply_tool = 1, reply_tool_calls = 2, reply_tool_continuations = 3,
  last_output_ms = 80, first_output_tokens = 10, output_chunks = 5, reasoning_chunks = 3, max_chunk_gap_ms = 24, non_stream = 1`, oldKey,
					`[{"account":"account","channel":"build","state":"failed","rate_limited":true},{"account":"account","channel":"build","state":"completed"}]`); err != nil {
					t.Fatal(err)
				}
			case "fork":
				oldRequested, oldResponse = "old-alias", "old-response"
				oldRate = 399.125
				if _, err := db.Exec(`ALTER TABLE requests ADD COLUMN average_tokens_per_second REAL NOT NULL DEFAULT 0;
 UPDATE requests SET requested_model = ?, response_model = ?, average_tokens_per_second = ?`, oldRequested, oldResponse, oldRate); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			logs := func(level, message string, attrs ...any) {
				if level != "INFO" {
					t.Errorf("%s %s %v", level, message, attrs)
				}
			}
			store, err := Open(path, logs)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			latency := time.Second + 500*time.Microsecond
			average := api.AverageTokensPerSecond(20, latency)
			store.Record(Row{ID: "new", Time: now.Add(time.Millisecond), Model: model, Account: "account", Channel: "build",
				Protocol: "openai-chat", APIKey: maskedFixtureKey, Status: 200, State: "completed",
				RequestedModel: "requested-alias", ResponseModel: "response-json-model", InputTokens: 5, CachedTokens: 3,
				Proof: api.ProofTiming{Total: 15 * time.Millisecond, Lock: time.Millisecond, Interaction: 2 * time.Millisecond,
					Refresh: 4 * time.Millisecond, Compute: 8 * time.Millisecond},
				Duration: latency, ReplyTokens: 15, ReasoningTokens: 5, TotalTokens: 20, AverageTokensPerSecond: average, UpstreamCalls: []api.UpstreamCall{}})
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			store, err = Open(path, logs)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			page, err := store.Records(context.Background(), api.UsageRecordQuery{From: now, To: now.Add(time.Second), Limit: 10})
			if err != nil || len(page.Items) != 2 {
				t.Fatalf("page=%+v err=%v", page, err)
			}
			if record := page.Items[0]; record.ID != "new" || record.Model != model || record.RequestedModel != "requested-alias" || record.ResponseModel != "response-json-model" || record.APIKey != maskedFixtureKey || record.CachedTokens != 3 {
				t.Fatalf("new record=%+v", record)
			}
			if record := page.Items[0]; record.AverageTokensPerSecond != average || record.DurationMS != 1000 {
				t.Fatalf("existing average was recomputed from rounded duration: %+v", record)
			}
			if record := page.Items[0]; record.ProofMS != 15 || record.ProofPhases.LockMS != 1 || record.ProofPhases.InteractionMS != 2 || record.ProofPhases.RefreshMS != 4 || record.ProofPhases.ComputeMS != 8 {
				t.Fatalf("proof timing lost during combined schema migration: %+v", record)
			}
			if record := page.Items[1]; record.ID != "old" || record.Model != model || record.RequestedModel != oldRequested || record.ResponseModel != oldResponse || record.APIKey != oldKey || record.CachedTokens != 0 {
				t.Fatalf("old record=%+v", record)
			}
			if record := page.Items[1]; record.AverageTokensPerSecond != oldRate {
				t.Fatalf("migrated output rate=%v, want %v", record.AverageTokensPerSecond, oldRate)
			}
			if record := page.Items[1]; record.ProofMS != 0 || record.ProofPhases != (api.ProofPhasesMS{}) {
				t.Fatalf("legacy record gained invented proof timing: %+v", record)
			}
			if tc.name == "upstream" {
				if record := page.Items[1]; record.LastOutputMS != 80 || record.FirstOutputTokens != 10 || record.OutputChunks != 5 ||
					record.ReasoningChunks != 3 || record.MaxChunkGapMS != 24 || !record.NonStream {
					t.Fatalf("upstream speed measurements changed: %+v", record)
				}
				var retired int
				if err := store.db.QueryRow(`SELECT SUM(reply_tool + 10*reply_tool_calls + 100*reply_tool_continuations) FROM requests`).Scan(&retired); err != nil || retired != 321 {
					t.Fatalf("migration unexpectedly touched retired columns: %d, %v", retired, err)
				}
			}
			pairs, err := store.UsagePairs(t.Context(), api.UsageQuery{From: now, To: now.Add(time.Second), Attempts: true})
			if err != nil || len(pairs) != 1 || pairs[0].Requests != oldCallCount || pairs[0].TotalTokens != 40 {
				t.Fatalf("wrong call count or tokens after migration: %+v, %v", pairs, err)
			}
			for _, bucket := range []time.Duration{time.Minute, time.Hour, 24 * time.Hour} {
				from := now.Truncate(bucket)
				query := api.UsageQuery{From: from, To: from.Add(bucket), Bucket: bucket, Location: time.UTC, Stack: "api_key"}
				attempts, err := store.UsagePairs(t.Context(), api.UsageQuery{From: query.From, To: query.To, Attempts: true})
				if err != nil || len(attempts) != 1 || attempts[0].Requests != pairs[0].Requests || attempts[0].Failed != pairs[0].Failed ||
					attempts[0].RateLimited != pairs[0].RateLimited || attempts[0].TotalTokens != pairs[0].TotalTokens {
					t.Fatalf("%s attempt rollup differs from raw records: %+v, %v (want %+v)", bucket, attempts, err, pairs)
				}
				report, err := store.Usage(t.Context(), query)
				if err != nil || report.Totals.Requests != 2 || report.Totals.TotalTokens != 60 || len(report.Groups["api_key"]) != 2 || len(report.Series) != 2 {
					t.Fatalf("%s aggregate lost or duplicated a request: %+v, %v", bucket, report, err)
				}
				if before, after := report.APIKeyCost[oldKey], report.APIKeyCost[maskedFixtureKey]; before <= 0 || after <= 0 || math.Abs(before+after-report.Cost) > 1e-12 {
					t.Fatalf("%s key costs=%v want sum %v", bucket, report.APIKeyCost, report.Cost)
				}
				query.Filters = api.UsageFilters{"api_key": {oldKey}}
				filtered, err := store.Usage(t.Context(), query)
				if err != nil || filtered.Totals.Requests != 1 || filtered.Totals.TotalTokens != 40 || filtered.Cost != report.APIKeyCost[oldKey] ||
					len(filtered.APIKeyCost) != 1 || !slices.Contains(filtered.Options["api_key"], maskedFixtureKey) {
					t.Fatalf("%s API key filter misstated legacy usage: %+v, %v", bucket, filtered, err)
				}
			}
		})
	}
}

func TestLedgerAttemptMigrationFailureRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requests.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.Exec(schema + `
 ALTER TABLE requests DROP COLUMN last_output_ms;
 DROP TABLE attempt_hours;
 CREATE TABLE attempt_hours (prior_total INTEGER NOT NULL);
 INSERT INTO attempt_hours VALUES (7);`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO requests (
 id, time, protocol, path, model, account, channel, status, state,
 duration_ms, first_event_ms, queue_ms, input_tokens, reasoning_tokens, reply_tokens, total_tokens, tool_calls, error, attempts, upstream_calls)
 VALUES ('old',?,'openai-chat','/v1/chat/completions','flash','account','build',200,'completed',100,20,0,10,10,30,40,0,'','[]','{}')`, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, func(string, string, ...any) {})
	if err == nil {
		store.Close()
		t.Fatal("invalid call data unexpectedly migrated")
	}
	var malformed *json.UnmarshalTypeError
	if !errors.As(err, &malformed) {
		t.Fatalf("migration did not reach the invalid call data: %v", err)
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var previous, added, rolledUp int
	if err := db.QueryRow(`SELECT (SELECT prior_total FROM attempt_hours),
 EXISTS(SELECT 1 FROM pragma_table_info('requests') WHERE name = 'last_output_ms'), EXISTS(SELECT 1 FROM hours)`).
		Scan(&previous, &added, &rolledUp); err != nil || previous != 7 || added != 0 || rolledUp != 0 {
		t.Fatalf("failed attempt migration left partial changes: total=%d, column=%d, rolled up=%d, err=%v", previous, added, rolledUp, err)
	}
}

const legacyBodiesSchema = `CREATE TABLE bodies (
 id TEXT PRIMARY KEY, time INTEGER NOT NULL, request TEXT NOT NULL, request_size INTEGER NOT NULL,
 response TEXT NOT NULL, response_size INTEGER NOT NULL)`

func TestLedgerSchemaDropsLegacyBodies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requests.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema + ";" + legacyBodiesSchema); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, id := range []string{"legacy", "existing"} {
		if _, err := db.Exec(`INSERT INTO bodies VALUES (?,?,?,?,?,?)`, id, now.UnixMilli(), "old request\n", 100, "old response", 200); err != nil {
			t.Fatal(err)
		}
	}
	compressedRequest, err := compress("new request")
	if err != nil {
		t.Fatal(err)
	}
	compressedResponse, err := compress("new response")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO request_bodies (id,time,request,request_size,response,response_size) VALUES (?,?,?,?,?,?)`, "existing", now.UnixMilli(), compressedRequest, 300, compressedResponse, 400); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		store, err := Open(path, func(string, string, ...any) {})
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		if _, err := store.RequestBody(t.Context(), "legacy"); !errors.Is(err, api.ErrRequestBodyNotFound) {
			t.Fatalf("legacy body was unexpectedly migrated: %v", err)
		}
		existing, err := store.RequestBody(t.Context(), "existing")
		if err != nil || existing.Request != "new request" || existing.Response != "new response" || existing.RequestSize != 300 || existing.ResponseSize != 400 {
			t.Fatalf("newer body overwritten: %+v, %v", existing, err)
		}
		var legacyTables int
		if err := store.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='bodies'`).Scan(&legacyTables); err != nil || legacyTables != 0 {
			t.Fatalf("legacy table not retired: %d, %v", legacyTables, err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExportRecordsModelColumns(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "requests.db"), func(level, message string, attrs ...any) { t.Errorf("%s %s %v", level, message, attrs) })
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UTC()
	calls := []api.UpstreamCall{{Account: "first", Channel: "build", State: "failed", RateLimited: true}}
	if err := store.write([]write{
		{row: &Row{ID: "new", Time: now.Add(time.Millisecond), Model: "resolved-model", RequestedModel: "=requested", ResponseModel: "+response", ModelGroup: "=group", ReplyTool: true, ReplyToolCalls: 2, ReplyToolContinuations: 1, APIKey: maskedFixtureKey,
			Duration: time.Second, LastOutput: 950 * time.Millisecond, FirstOutputTokens: 2, OutputChunks: 4, ReasoningChunks: 2,
			MaxChunkGap: 105 * time.Millisecond, NonStream: true, ReplyTokens: 3, ToolCalls: 1, AverageTokensPerSecond: 2.875, UpstreamCalls: calls}},
		{row: &Row{ID: "old", Time: now, Model: "legacy-model", Duration: 500 * time.Millisecond, ReplyTokens: 3, ReasoningTokens: 2}},
		{row: &Row{ID: "unsent", Time: now.Add(-time.Millisecond), UpstreamCalls: []api.UpstreamCall{}}},
	}); err != nil {
		t.Fatal(err)
	}
	query := api.UsageRecordQuery{From: now.Add(-time.Second), To: now.Add(time.Second), Limit: 3}
	page, err := store.Records(t.Context(), query)
	if err != nil || len(page.Items) != 3 || !slices.Equal(page.Items[0].UpstreamCalls, calls) || page.Items[1].UpstreamCalls != nil ||
		page.Items[2].UpstreamCalls == nil || len(page.Items[2].UpstreamCalls) != 0 || page.Items[0].AverageTokensPerSecond != 2.875 || page.Items[1].AverageTokensPerSecond != 10 {
		t.Fatalf("record detail lost speed or call observations: %+v, %v", page, err)
	}
	if record := page.Items[0]; record.LastOutputMS != 950 || record.FirstOutputTokens != 2 || record.OutputChunks != 4 ||
		record.ReasoningChunks != 2 || record.MaxChunkGapMS != 105 || !record.NonStream || record.ToolCalls != 1 || record.ModelGroup != "=group" || !record.ReplyTool || record.ReplyToolCalls != 2 || record.ReplyToolContinuations != 1 {
		t.Fatalf("record detail lost stream or tool call measurements: %+v", record)
	}
	var output strings.Builder
	if err := store.ExportRecords(t.Context(), query, &output); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(output.String(), "\xef\xbb\xbf"))).ReadAll()
	if err != nil || len(records) != 4 {
		t.Fatalf("records=%v err=%v", records, err)
	}
	wantHeader := []string{
		"time", "id", "protocol", "path", "model", "account", "channel", "api_key", "status", "state", "duration_ms", "first_event_ms",
		"queue_ms", "input_tokens", "cached_tokens", "reasoning_tokens", "reply_tokens", "total_tokens", "tool_calls", "error", "attempts",
		"requested_model", "response_model",
		"proof_ms", "proof_lock_ms", "proof_interaction_ms", "proof_refresh_ms", "proof_compute_ms",
		"average_tokens_per_second", "upstream_calls",
		"last_output_ms", "first_output_tokens", "output_chunks", "reasoning_chunks", "max_chunk_gap_ms", "non_stream",
		"model_group", "reply_tool", "reply_tool_calls", "reply_tool_continuations",
	}
	if !slices.Equal(records[0], wantHeader) {
		t.Fatalf("header=%v want=%v", records[0], wantHeader)
	}
	if record := records[1]; record[1] != "new" || record[4] != "resolved-model" || record[7] != maskedFixtureKey || record[14] != "0" || record[20] != "[]" || record[21] != "'=requested" || record[22] != "'+response" {
		t.Fatalf("new record=%v", record)
	}
	if record := records[2]; record[1] != "old" || record[4] != "legacy-model" || record[7] != "" || record[14] != "0" || record[20] != "[]" || record[21] != "" || record[22] != "" {
		t.Fatalf("old record=%v", record)
	}
	if records[1][28] != "2.875" || records[2][28] != "10" || !strings.Contains(records[1][29], `"rate_limited":true`) || records[2][29] != "" || records[3][29] != "[]" {
		t.Fatalf("export lost stored/fallback speed or observed calls: %v", records)
	}
	if !slices.Equal(records[1][30:], []string{"950", "2", "4", "2", "105", "true", "'=group", "true", "2", "1"}) ||
		!slices.Equal(records[2][30:], []string{"0", "0", "0", "0", "0", "false", "", "false", "0", "0"}) || records[1][18] != "1" {
		t.Fatalf("export lost stream or tool call measurements: %v", records)
	}
	if _, err := store.db.Exec(`UPDATE requests SET upstream_calls = '{}' WHERE id = 'new'`); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if _, err := store.Records(t.Context(), query); err == nil {
		t.Fatal("detail accepted invalid call data")
	}
	if err := store.ExportRecords(t.Context(), query, &output); err == nil || output.Len() != 0 {
		t.Fatalf("invalid first row committed an export: %q, %v", output.String(), err)
	}
}

func TestLedgerTimeZoneChange(t *testing.T) {
	local := time.Local
	t.Cleanup(func() { time.Local = local })
	logs := func(level, message string, attrs ...any) {
		if level != "INFO" {
			t.Errorf("%s %s %v", level, message, attrs)
		}
	}
	path := filepath.Join(t.TempDir(), "requests.db")
	time.Local = time.FixedZone("UTC+8", 8*60*60)
	store, err := Open(path, logs)
	if err != nil {
		t.Fatal(err)
	}
	midnight := time.Now().UTC().Truncate(24 * time.Hour).Add(-48 * time.Hour)
	at := midnight.Add(15*time.Hour + 30*time.Minute)
	store.Record(Row{ID: "a", Time: at, Model: "flash", Account: "account", State: "completed", Duration: 2 * time.Second, InputTokens: 10, TotalTokens: 30})
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("UTC+9", 9*60*60)
	time.Local = zone
	store, err = Open(path, logs)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	usage := func(from, to time.Time, bucket time.Duration) api.UsageReport {
		t.Helper()
		report, err := store.Usage(context.Background(), api.UsageQuery{From: from, To: to, Bucket: bucket, Location: zone, Stack: "model"})
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	// day 是 at 在 UTC+9 所在本地日的起点
	day := midnight.Add(15 * time.Hour)
	if report := usage(day, day.Add(24*time.Hour), 24*time.Hour); report.Totals.Requests != 1 || report.Totals.TotalTokens != 30 || report.Previous.Requests != 0 {
		t.Fatalf("本地日 totals=%+v previous=%+v", report.Totals, report.Previous)
	}
	if report := usage(day, day.Add(time.Hour), time.Hour); report.Totals.Requests != 1 || report.Totals.Duration.AvgMS != 2000 {
		t.Fatalf("小时 totals=%+v", report.Totals)
	}
	if report := usage(at.Add(-time.Minute), at.Add(time.Minute), time.Minute); report.Totals.Requests != 1 || report.Totals.InputTokens != 10 {
		t.Fatalf("原始记录 totals=%+v", report.Totals)
	}
	for _, span := range []time.Duration{time.Hour, 24 * time.Hour} {
		pairs, err := store.UsagePairs(t.Context(), api.UsageQuery{From: day, To: day.Add(span), Attempts: true})
		if err != nil || len(pairs) != 1 || pairs[0].Requests != 1 || pairs[0].TotalTokens != 30 {
			t.Fatalf("%s attempt rollup lost calls after time zone change: %+v, %v", span, pairs, err)
		}
	}
	var start int64
	if err := store.db.QueryRow(`SELECT start FROM attempt_days`).Scan(&start); err != nil || start != day.UnixMilli() {
		t.Fatalf("attempt day remained on old time zone: %v, %v", time.UnixMilli(start), err)
	}
}
