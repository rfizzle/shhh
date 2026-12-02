package storage

import "time"

type RequestRecord struct {
	Provider  string
	Model     string
	Prompt    string
	Command   string
	Action    string
	TTFT      *time.Duration
	Duration  *time.Duration
	TokensIn  *int64
	TokensOut *int64
	// Cost is what the session billed the request, summed over every request
	// the interaction made. Nil is a model nothing could price.
	Cost    *float64
	Success bool
}

func (db *DB) RecordRequest(r RequestRecord) (int64, error) {
	var ttftMs, durationMs *int64
	if r.TTFT != nil {
		v := r.TTFT.Milliseconds()
		ttftMs = &v
	}
	if r.Duration != nil {
		v := r.Duration.Milliseconds()
		durationMs = &v
	}
	success := 0
	if r.Success {
		success = 1
	}
	res, err := db.sql.Exec(
		`INSERT INTO requests (provider, model, prompt, command, action, ttft_ms, duration_ms, tokens_in, tokens_out, est_cost, success)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Provider, r.Model, r.Prompt, r.Command, r.Action,
		ttftMs, durationMs, r.TokensIn, r.TokensOut, r.Cost, success,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateRequestTokens revises a recorded request's token totals and what they
// were billed. A one-shot
// can spend after its row is written — the description generated for a saved
// snippet is a request like any other — and a row that stopped counting when
// it was inserted understates what the interaction cost.
func (db *DB) UpdateRequestTokens(requestID int64, tokensIn, tokensOut *int64, cost *float64) error {
	_, err := db.sql.Exec(
		`UPDATE requests SET tokens_in = ?, tokens_out = ?, est_cost = ? WHERE id = ?`,
		tokensIn, tokensOut, cost, requestID)
	return err
}

func (db *DB) RecordExitCode(requestID int64, exitCode int) error {
	_, err := db.sql.Exec(`UPDATE requests SET exit_code = ? WHERE id = ?`, exitCode, requestID)
	return err
}

type UnratedRequest struct {
	ID        int64
	CreatedAt time.Time
	Prompt    string
	Command   string
	Action    string
	ExitCode  *int64
}

// ListUnrated returns recent requests that produced a command the user acted
// on but hasn't rated yet, newest first.
func (db *DB) ListUnrated(limit int) ([]UnratedRequest, error) {
	return queryRows(db, func(row rowScanner) (UnratedRequest, error) {
		var (
			r         UnratedRequest
			createdAt string
		)
		if err := row.Scan(&r.ID, &createdAt, &r.Prompt, &r.Command, &r.Action, &r.ExitCode); err != nil {
			return r, err
		}
		r.CreatedAt, _ = time.Parse("2006-01-02T15:04:05.000Z", createdAt)
		return r, nil
	}, `SELECT id, created_at, prompt, command, action, exit_code
		 FROM requests
		 WHERE rating IS NULL
		   AND command != ''
		   AND action IN ('run', 'run-all', 'run-step', 'copy', 'edit', 'save')
		 ORDER BY id DESC
		 LIMIT ?`, limit)
}

// RateRequest records a thumbs-up (true) or thumbs-down (false) for a
// request.
func (db *DB) RateRequest(id int64, up bool) error {
	rating := 0
	if up {
		rating = 1
	}
	_, err := db.sql.Exec(`UPDATE requests SET rating = ? WHERE id = ?`, rating, id)
	return err
}

// Billed is what the rows of a group that carry a billed cost add up to. Rows
// recorded before the cost was kept have none: a reader holds them apart, by
// the tokens the group has beyond CostedIn and CostedOut, rather than
// mistaking their absence for a price.
type Billed struct {
	Cost      float64
	Costed    int
	CostedIn  int64
	CostedOut int64
}

// billedColumns is the select list that fills a Billed, over a table with
// est_cost, tokens_in and tokens_out.
const billedColumns = `COALESCE(SUM(est_cost), 0), COUNT(est_cost),
	COALESCE(SUM(CASE WHEN est_cost IS NOT NULL THEN tokens_in END), 0),
	COALESCE(SUM(CASE WHEN est_cost IS NOT NULL THEN tokens_out END), 0)`

func (b *Billed) fields() []any { return []any{&b.Cost, &b.Costed, &b.CostedIn, &b.CostedOut} }

type ProviderMetrics struct {
	Billed
	Provider        string
	Model           string
	Count           int
	SuccessRate     float64
	AvgTTFT         *float64
	P95TTFT         *float64
	AvgDuration     *float64
	P95Duration     *float64
	TotalTokensIn   *int64
	TotalTokensOut  *int64
	ExecCount       int
	ExecSuccessRate *float64
	RatedCount      int
	RatingRate      *float64
}

// MetricsSummary aggregates recorded requests per provider and model since
// the cutoff, most-used first. A zero cutoff is every request ever recorded,
// which is what `shhh metrics` reads without a --window.
func (db *DB) MetricsSummary(since time.Time) ([]ProviderMetrics, error) {
	return queryRows(db, scanFields(func(m *ProviderMetrics) []any {
		return append([]any{
			&m.Provider, &m.Model, &m.Count, &m.SuccessRate,
			&m.AvgTTFT, &m.P95TTFT, &m.AvgDuration, &m.P95Duration,
			&m.TotalTokensIn, &m.TotalTokensOut,
			&m.ExecCount, &m.ExecSuccessRate,
			&m.RatedCount, &m.RatingRate,
		}, m.fields()...)
	}), `
		WITH ranked AS (
			SELECT provider, model, success, ttft_ms, duration_ms, tokens_in, tokens_out, est_cost, exit_code, rating,
			       PERCENT_RANK() OVER (PARTITION BY provider, model ORDER BY ttft_ms) AS ttft_rank,
			       PERCENT_RANK() OVER (PARTITION BY provider, model ORDER BY duration_ms) AS dur_rank
			FROM requests WHERE created_at >= ?
		)
		SELECT
			provider, model,
			COUNT(*) as count,
			AVG(CAST(success AS REAL)) as success_rate,
			AVG(ttft_ms) as avg_ttft,
			MAX(CASE WHEN ttft_rank >= 0.95 THEN ttft_ms END) as p95_ttft,
			AVG(duration_ms) as avg_duration,
			MAX(CASE WHEN dur_rank >= 0.95 THEN duration_ms END) as p95_duration,
			SUM(tokens_in) as total_tokens_in,
			SUM(tokens_out) as total_tokens_out,
			COUNT(exit_code) as exec_count,
			AVG(CASE WHEN exit_code IS NOT NULL THEN CAST(CASE WHEN exit_code = 0 THEN 1 ELSE 0 END AS REAL) END) as exec_success_rate,
			COUNT(rating) as rated_count,
			AVG(CAST(rating AS REAL)) as rating_rate,
			`+billedColumns+`
		FROM ranked
		GROUP BY provider, model
		ORDER BY count DESC`, observeCutoff(since))
}

// MetricsDayTokens is one model's token use on one calendar day (UTC, the way
// every row is stamped). It is what the metrics screen's per-model sparkline
// is drawn from: the columns were always in `requests` and nothing had ever
// read them by day.
type MetricsDayTokens struct {
	Provider  string
	Model     string
	Day       string
	TokensIn  int64
	TokensOut int64
}

// MetricsTokensByDay aggregates request tokens per provider/model per day
// since the cutoff, oldest day first.
func (db *DB) MetricsTokensByDay(since time.Time) ([]MetricsDayTokens, error) {
	return queryRows(db, scanFields(func(d *MetricsDayTokens) []any {
		return []any{&d.Provider, &d.Model, &d.Day, &d.TokensIn, &d.TokensOut}
	}), `SELECT provider, model, substr(created_at, 1, 10) AS day,
		        COALESCE(SUM(tokens_in), 0), COALESCE(SUM(tokens_out), 0)
		 FROM requests WHERE created_at >= ?
		 GROUP BY provider, model, day ORDER BY day`, observeCutoff(since))
}

// MetricsActionUsage is what became of the commands one model answered with,
// and what those answers cost in tokens. Success is carried alongside the
// action because a request that never answered is not a category of what was
// done with it — it is the cost of nothing having been done at all.
type MetricsActionUsage struct {
	Billed
	Provider  string
	Model     string
	Action    string
	Success   bool
	Count     int
	TokensIn  int64
	TokensOut int64
}

// MetricsByAction aggregates requests by provider/model/action/success since
// the cutoff, most-frequent first. The model stays in the grouping because
// tokens are priced per model: a split of spend that summed tokens across
// models first would be pricing gpt-5.2's output at gemini's rate.
func (db *DB) MetricsByAction(since time.Time) ([]MetricsActionUsage, error) {
	return queryRows(db, func(r rowScanner) (MetricsActionUsage, error) {
		var (
			u       MetricsActionUsage
			success int
		)
		if err := r.Scan(append([]any{&u.Provider, &u.Model, &u.Action, &success,
			&u.Count, &u.TokensIn, &u.TokensOut}, u.fields()...)...); err != nil {
			return u, err
		}
		u.Success = success != 0
		return u, nil
	}, `SELECT provider, model, action, success, COUNT(*),
		        COALESCE(SUM(tokens_in), 0), COALESCE(SUM(tokens_out), 0),
		        `+billedColumns+`
		 FROM requests WHERE created_at >= ?
		 GROUP BY provider, model, action, success ORDER BY COUNT(*) DESC`, observeCutoff(since))
}
