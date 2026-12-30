package requestdb

import (
	"bufio"
	"cmp"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/api"
)

// exportColumns 是请求记录与 CSV 导出共用的明细列
const exportColumns = `r.id, r.time, r.protocol, r.path, r.model, r.account, r.channel, r.api_key, r.status, r.state,
 r.duration_ms, r.first_event_ms, r.queue_ms, r.input_tokens, r.cached_tokens, r.reasoning_tokens, r.reply_tokens, r.total_tokens,
 r.tool_calls, r.error, r.attempts, r.requested_model, r.response_model, r.average_tokens_per_second,
 r.proof_ms, r.proof_lock_ms, r.proof_interaction_ms, r.proof_refresh_ms, r.proof_compute_ms, r.upstream_calls,
 r.last_output_ms, r.first_output_tokens, r.output_chunks, r.reasoning_chunks, r.max_chunk_gap_ms, r.non_stream,
 r.model_group, r.reply_tool, r.reply_tool_calls, r.reply_tool_continuations`

const recordColumns = exportColumns + `,
 EXISTS(SELECT 1 FROM request_bodies b WHERE b.id = r.id)`

func recordFilter(query api.UsageRecordQuery) (string, []any) {
	return recordWhere(query, nil)
}

func recordWhere(query api.UsageRecordQuery, before *api.UsageCursor) (string, []any) {
	clause, filterArgs := filterSQL(query.Filters)
	fromMS, toMS := query.From.UnixMilli(), query.To.UnixMilli()
	var where string
	var args []any
	if before != nil && before.Time.UnixMilli() < toMS {
		where = ` WHERE r.time >= ? AND (r.time, r.id) < (?, ?)`
		args = append(make([]any, 0, 3+len(filterArgs)+3), fromMS, before.Time.UnixMilli(), before.ID)
	} else {
		where = ` WHERE r.time >= ? AND r.time < ?`
		args = append(make([]any, 0, 2+len(filterArgs)+3), fromMS, toMS)
	}
	where += ` AND ` + usageRows + strings.ReplaceAll(clause, " AND ", " AND r.")
	args = append(args, filterArgs...)
	if query.Status != 0 {
		where += ` AND r.status = ?`
		args = append(args, query.Status)
	}
	if query.Search != "" {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query.Search) + "%"
		where += ` AND (r.id LIKE ? ESCAPE '\' OR r.error LIKE ? ESCAPE '\' OR r.account LIKE ? ESCAPE '\'
			OR r.model LIKE ? ESCAPE '\' OR r.model_group LIKE ? ESCAPE '\')`
		args = append(args, pattern, pattern, pattern, pattern, pattern)
	}
	return where, args
}

// exportScanTargets shares the detail column order with CSV; reserve one slot for HasBody.
func exportScanTargets(record *api.UsageRecord, at *int64, attempts, calls *string) []any {
	return append(make([]any, 0, 41),
		&record.ID, at, &record.Protocol, &record.Path, &record.Model, &record.Account, &record.Channel, &record.APIKey,
		&record.Status, &record.State, &record.DurationMS, &record.FirstEventMS, &record.QueueMS, &record.InputTokens, &record.CachedTokens,
		&record.ReasoningTokens, &record.ReplyTokens, &record.TotalTokens, &record.ToolCalls, &record.Error, attempts,
		&record.RequestedModel, &record.ResponseModel, &record.AverageTokensPerSecond,
		&record.ProofMS, &record.ProofPhases.LockMS, &record.ProofPhases.InteractionMS, &record.ProofPhases.RefreshMS, &record.ProofPhases.ComputeMS, calls,
		&record.LastOutputMS, &record.FirstOutputTokens, &record.OutputChunks, &record.ReasoningChunks, &record.MaxChunkGapMS, &record.NonStream,
		&record.ModelGroup, &record.ReplyTool, &record.ReplyToolCalls, &record.ReplyToolContinuations,
	)
}

func recordOutputRate(record *api.UsageRecord) float64 {
	if record.AverageTokensPerSecond != 0 {
		return record.AverageTokensPerSecond
	}
	// Older ledgers without stream measurements keep the end-to-end estimate.
	if record.LastOutputMS != 0 || record.FirstOutputTokens != 0 || record.OutputChunks != 0 ||
		record.ReasoningChunks != 0 || record.MaxChunkGapMS != 0 || record.NonStream {
		return api.ComputeRequestSpeed(api.RequestSpeedInput{
			DurationMS: float64(record.DurationMS), FirstEventMS: float64(record.FirstEventMS), LastOutputMS: float64(record.LastOutputMS),
			AttemptStartMS: float64(record.QueueMS), ProofMS: float64(record.ProofMS), AttemptCount: len(record.Attempts),
			ReasoningTokens: record.ReasoningTokens, ReplyTokens: record.ReplyTokens, FirstOutputTokens: record.FirstOutputTokens,
			OutputChunks: record.OutputChunks, ReasoningChunks: record.ReasoningChunks, MaxChunkGapMS: float64(record.MaxChunkGapMS),
			ToolCalls: record.ToolCalls, NonStream: record.NonStream,
		}).TokensPerSecond
	}
	return api.AverageTokensPerSecond(record.ReplyTokens+record.ReasoningTokens, time.Duration(record.DurationMS)*time.Millisecond)
}

func decodeRecordLists(record *api.UsageRecord, attempts, calls string) error {
	if attempts == "" || attempts == "[]" {
		record.Attempts = []api.RequestAttempt{}
	} else if err := json.Unmarshal([]byte(attempts), &record.Attempts); err != nil {
		return err
	}
	switch calls {
	case "":
		record.UpstreamCalls = nil
	case "[]":
		record.UpstreamCalls = []api.UpstreamCall{}
	default:
		return json.Unmarshal([]byte(calls), &record.UpstreamCalls)
	}
	return nil
}

// scanRecord 读取一条请求记录
func scanRecord(rows *sql.Rows) (api.UsageRecord, error) {
	var record api.UsageRecord
	var at int64
	var attempts, calls string
	if err := rows.Scan(append(exportScanTargets(&record, &at, &attempts, &calls), &record.HasBody)...); err != nil {
		return record, err
	}
	record.Time = time.UnixMilli(at).UTC()
	if err := decodeRecordLists(&record, attempts, calls); err != nil {
		return record, err
	}
	record.AverageTokensPerSecond = recordOutputRate(&record)
	return record, nil
}

// Records 按完成时间倒序返回一页请求记录
func (store *Store) Records(ctx context.Context, query api.UsageRecordQuery) (api.UsageRecordPage, error) {
	clause, args := recordWhere(query, query.Before)
	rows, err := store.db.QueryContext(ctx, `SELECT `+recordColumns+` FROM requests r`+clause+
		` ORDER BY r.time DESC, r.id DESC LIMIT ?`, append(args, query.Limit+1)...)
	if err != nil {
		return api.UsageRecordPage{}, err
	}
	page := api.UsageRecordPage{Items: []api.UsageRecord{}}
	for rows.Next() {
		record, err := scanRecord(rows)
		if err != nil {
			return api.UsageRecordPage{}, errors.Join(err, rows.Close())
		}
		page.Items = append(page.Items, record)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return api.UsageRecordPage{}, err
	}
	if len(page.Items) > query.Limit {
		page.Items = page.Items[:query.Limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = api.EncodeUsageCursor(api.UsageCursor{Time: last.Time, ID: last.ID})
	}
	return page, nil
}

var csvHeader = []string{
	"time", "id", "protocol", "path", "model", "account", "channel", "api_key", "status", "state", "duration_ms", "first_event_ms",
	"queue_ms", "input_tokens", "cached_tokens", "reasoning_tokens", "reply_tokens", "total_tokens", "tool_calls", "error", "attempts",
	"requested_model", "response_model",
	"proof_ms", "proof_lock_ms", "proof_interaction_ms", "proof_refresh_ms", "proof_compute_ms",
	"average_tokens_per_second", "upstream_calls",
	"last_output_ms", "first_output_tokens", "output_chunks", "reasoning_chunks", "max_chunk_gap_ms", "non_stream",
	"model_group", "reply_tool", "reply_tool_calls", "reply_tool_continuations",
}

func milliseconds(value float64) string {
	return strconv.FormatFloat(value, 'f', 0, 64)
}

// csvText 为可能被电子表格当作公式的文本加单引号前缀
func csvText(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}
	return value
}

// ExportRecords 以带 BOM 的 UTF-8 CSV 按完成时间倒序写出范围内全部符合条件的请求记录
func (store *Store) ExportRecords(ctx context.Context, query api.UsageRecordQuery, output io.Writer) error {
	clause, args := recordFilter(query)
	rows, err := store.db.QueryContext(ctx, `SELECT `+exportColumns+` FROM requests r`+clause+` ORDER BY r.time DESC, r.id DESC`, args...)
	if err != nil {
		return err
	}
	buffer := bufio.NewWriter(output)
	if _, err := buffer.WriteString("\xef\xbb\xbf"); err != nil {
		return errors.Join(err, rows.Close())
	}
	writer := csv.NewWriter(buffer)
	if err := writer.Write(csvHeader); err != nil {
		return errors.Join(err, rows.Close())
	}
	line := make([]string, len(csvHeader))
	var record api.UsageRecord
	var at int64
	var attempts, calls string
	dest := exportScanTargets(&record, &at, &attempts, &calls)
	for rows.Next() {
		record = api.UsageRecord{}
		if err := rows.Scan(dest...); err != nil {
			return errors.Join(err, rows.Close())
		}
		if err := decodeRecordLists(&record, attempts, calls); err != nil {
			return errors.Join(err, rows.Close())
		}
		line[0] = time.UnixMilli(at).UTC().Format(time.RFC3339Nano)
		line[1] = record.ID
		line[2] = record.Protocol
		line[3] = csvText(record.Path)
		line[4] = csvText(record.Model)
		line[5] = csvText(record.Account)
		line[6] = record.Channel
		line[7] = record.APIKey
		line[8] = strconv.Itoa(record.Status)
		line[9] = record.State
		line[10] = strconv.FormatInt(record.DurationMS, 10)
		line[11] = strconv.FormatInt(record.FirstEventMS, 10)
		line[12] = strconv.FormatInt(record.QueueMS, 10)
		line[13] = strconv.FormatInt(record.InputTokens, 10)
		line[14] = strconv.FormatInt(record.CachedTokens, 10)
		line[15] = strconv.FormatInt(record.ReasoningTokens, 10)
		line[16] = strconv.FormatInt(record.ReplyTokens, 10)
		line[17] = strconv.FormatInt(record.TotalTokens, 10)
		line[18] = strconv.Itoa(record.ToolCalls)
		line[19] = csvText(record.Error)
		line[20] = cmp.Or(attempts, "[]")
		line[21] = csvText(record.RequestedModel)
		line[22] = csvText(record.ResponseModel)
		line[23] = strconv.FormatInt(record.ProofMS, 10)
		line[24] = milliseconds(record.ProofPhases.LockMS)
		line[25] = milliseconds(record.ProofPhases.InteractionMS)
		line[26] = milliseconds(record.ProofPhases.RefreshMS)
		line[27] = milliseconds(record.ProofPhases.ComputeMS)
		line[28] = strconv.FormatFloat(recordOutputRate(&record), 'f', -1, 64)
		line[29] = calls
		line[30] = strconv.FormatInt(record.LastOutputMS, 10)
		line[31] = strconv.FormatInt(record.FirstOutputTokens, 10)
		line[32] = strconv.Itoa(record.OutputChunks)
		line[33] = strconv.Itoa(record.ReasoningChunks)
		line[34] = strconv.FormatInt(record.MaxChunkGapMS, 10)
		line[35] = strconv.FormatBool(record.NonStream)
		line[36] = csvText(record.ModelGroup)
		line[37] = strconv.FormatBool(record.ReplyTool)
		line[38] = strconv.Itoa(record.ReplyToolCalls)
		line[39] = strconv.Itoa(record.ReplyToolContinuations)
		if err := writer.Write(line); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	writer.Flush()
	return errors.Join(writer.Error(), buffer.Flush())
}
