package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// WorkerSample is one measurement of a worker's machine and its taken slots.
type WorkerSample struct {
	TS          int64   `json:"ts"`
	Jobs        int     `json:"jobs"`
	Weight      int     `json:"weight"`
	CPUs        int     `json:"cpus"`
	CPUPct      float64 `json:"cpu_pct"`
	IOWaitPct   float64 `json:"iowait_pct"`
	StealPct    float64 `json:"steal_pct"`
	Load1       float64 `json:"load1"`
	MemTotalMB  int64   `json:"mem_total_mb"`
	MemAvailMB  int64   `json:"mem_avail_mb"`
	SwapUsedMB  int64   `json:"swap_used_mb"`
	DiskUtilPct float64 `json:"disk_util_pct"`
	DiskReadMB  float64 `json:"disk_read_mb"`
	DiskWriteMB float64 `json:"disk_write_mb"`
	DiskIOPS    float64 `json:"disk_iops"`
	DiskFreeMB  int64   `json:"disk_free_mb"`
	WaitCPUPct  float64 `json:"wait_cpu_pct"`
	WaitMemPct  float64 `json:"wait_mem_pct"`
	WaitIOPct   float64 `json:"wait_io_pct"`
}

// The measurements are stored as JSON: they are always read whole, and a new one
// needs no migration.
const performanceSchema = `
CREATE TABLE IF NOT EXISTS worker_samples (
	worker_id TEXT NOT NULL,
	ts        INTEGER NOT NULL,
	data      TEXT NOT NULL,
	PRIMARY KEY (worker_id, ts)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_worker_samples_ts ON worker_samples(ts);
`

func (s *Store) AddWorkerSamples(ctx context.Context, workerID string, samples []WorkerSample) error {
	if len(samples) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, smp := range samples {
			data, err := json.Marshal(smp)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO worker_samples(worker_id,ts,data) VALUES(?,?,?)`, workerID, smp.TS, data); err != nil {
				return err
			}
		}
		return nil
	})
}

// WorkerSamples returns a worker's measurements in a time range, the oldest first.
func (s *Store) WorkerSamples(ctx context.Context, workerID string, from, to int64) ([]WorkerSample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM worker_samples WHERE worker_id=? AND ts BETWEEN ? AND ? ORDER BY ts`, workerID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkerSample{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var smp WorkerSample
		if err := json.Unmarshal(data, &smp); err != nil {
			return nil, err
		}
		out = append(out, smp)
	}
	return out, rows.Err()
}

func (s *Store) PruneWorkerSamples(ctx context.Context, before int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM worker_samples WHERE ts<?`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// JobTiming is where the time of one executed job went.
type JobTiming struct {
	JobID       int64
	TestID      int64
	TestName    string
	WorkerID    string
	WorkerName  string // empty when the worker is gone
	Concurrency int
	Weight      int
	ClaimedAt   int64
	CompletedAt int64 // 0 while running
	DurationMs  int64
	Steps       json.RawMessage // DAG steps, by name
	Services    json.RawMessage // start results, by service
	Progress    map[string]int64
}

// timingBatch bounds one query: the hub has a single database connection and
// everybody else waits while a query holds it.
const timingBatch = 100

// RunJobTimings calls fn for each job of the run a worker took.
func (s *Store) RunJobTimings(ctx context.Context, runID string, fn func(JobTiming)) error {
	for after := int64(0); ; {
		batch, err := s.runJobTimings(ctx, runID, after)
		if err != nil {
			return err
		}
		for _, j := range batch {
			fn(j)
		}
		if len(batch) < timingBatch {
			return nil
		}
		after = batch[len(batch)-1].JobID
	}
}

func (s *Store) runJobTimings(ctx context.Context, runID string, after int64) ([]JobTiming, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT j.id,j.test_id,t.name,j.worker_id,COALESCE(w.name,''),COALESCE(w.concurrency,0),j.weight,
			j.claimed_at,j.completed_at,j.duration_ms,COALESCE(json_extract(j.dag,'$.steps'),''),
			CASE WHEN json_valid(j.step_results) THEN COALESCE(json_extract(j.step_results,'$.start_services.data.services'),'') ELSE '' END,
			COALESCE((SELECT json_group_object(p.step,p.duration_ms) FROM step_progress p WHERE p.job_id=j.id),'{}')
		FROM jobs j JOIN tests t ON t.id=j.test_id LEFT JOIN workers w ON w.id=j.worker_id
		WHERE j.run_id=? AND j.id>? AND j.claimed_at>0 ORDER BY j.id LIMIT ?`, runID, after, timingBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobTiming
	for rows.Next() {
		var j JobTiming
		var steps, services, progress string
		if err := rows.Scan(&j.JobID, &j.TestID, &j.TestName, &j.WorkerID, &j.WorkerName, &j.Concurrency, &j.Weight,
			&j.ClaimedAt, &j.CompletedAt, &j.DurationMs, &steps, &services, &progress); err != nil {
			return nil, err
		}
		j.Steps, j.Services = json.RawMessage(steps), json.RawMessage(services)
		if err := json.Unmarshal([]byte(progress), &j.Progress); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
