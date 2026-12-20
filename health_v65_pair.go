package main

import (
	"context"
	"database/sql"
	"errors"
)

const v65PairTable = `CREATE TABLE IF NOT EXISTS health_full_batch (
	run_id TEXT PRIMARY KEY, batch_id TEXT NOT NULL
);`

var errV65PairNotAdmitted = errors.New("both local measurement workers must be ready and independent")

// Pair orchestration consumes existing operator-approved workers. It does
// not accept a peer host, open a listener, discover hosts, or bypass either
// worker's separate metered policy. A future remote transport must
// authenticate both nodes before calling the same comparison core.
type v65PairAdmission struct {
	Batch, Left, Right string
}

func v65StartLocalPair(ctx context.Context, left, right *v65JobWorker, a, b [5]v65JobStage) (v65PairAdmission, error) {
	var out v65PairAdmission
	if ctx == nil || ctx.Err() != nil || left == nil || right == nil || left == right ||
		left.store.db == nil || right.store.db == nil || left.store.db == right.store.db ||
		left.fingerprint == "" || left.fingerprint != right.fingerprint || left.receipt == "" ||
		right.receipt == "" || left.receipt == right.receipt || left.measurementScope == "" || right.measurementScope == "" || left.measurementScope == right.measurementScope {
		return out, errV65PairNotAdmitted
	}
	for i := range a {
		if a[i].Run == nil || b[i].Run == nil {
			return out, errV65PairNotAdmitted
		}
	}
	pair := v65PairAdmission{Batch: randomID(), Left: randomID(), Right: randomID()}
	goTogether := make(chan struct{})
	wrapper := func(stages [5]v65JobStage) [5]v65JobStage {
		first := stages[0].Run
		stages[0].Run = func(run context.Context, publish v65JobProgress, save v65SaveEvidence) error {
			select {
			case <-goTogether:
				if e := run.Err(); e != nil {
					return e
				}
				return first(run, publish, save)
			case <-run.Done():
				return run.Err()
			}
		}
		return stages
	}
	ok, e := left.startInBatch(ctx, pair.Left, pair.Batch, wrapper(a))
	if e != nil || !ok {
		return out, errV65PairNotAdmitted
	}
	ok, e = right.startInBatch(ctx, pair.Right, pair.Batch, wrapper(b))
	if e != nil || !ok {
		left.stop(pair.Left)
		return out, errV65PairNotAdmitted
	}
	close(goTogether)
	return pair, nil
}

type v65PairedEvidence struct {
	Batch, ID, Identity string
	Started, Ended      int64
	State               string
	WireBytes           uint64
	Rows                []v65Evidence
}

type v65PairResult struct {
	Comparable                    bool
	Reason                        string
	LeftWireBytes, RightWireBytes uint64
	Latency                       []v65LatencyChange `json:",omitempty"`
}

func (s v65JobStore) paired(id string) (v65PairedEvidence, error) {
	var out v65PairedEvidence
	e := s.db.QueryRow(`SELECT b.batch_id,r.id,p.fingerprint,r.stamp,r.ended,r.state,r.bytes
	FROM health_full_batch b JOIN health_full_runs r ON r.id=b.run_id
	JOIN health_full_plan_identity p ON p.run_id=r.id WHERE r.id=?`, id).Scan(
		&out.Batch, &out.ID, &out.Identity, &out.Started, &out.Ended, &out.State, &out.WireBytes)
	if e != nil {
		return out, e
	}
	out.Rows, e = s.evidence(id)
	return out, e
}

func v65PairRead(left, right v65JobStore, ad v65PairAdmission) (v65PairResult, error) {
	if left.db == right.db || left.db == nil || right.db == nil {
		return v65PairResult{Reason: "need-two-independent-nodes"}, nil
	}
	a, e := left.paired(ad.Left)
	if e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return v65PairResult{Reason: "missing-batch-evidence"}, nil
		}
		return v65PairResult{}, e
	}
	b, e := right.paired(ad.Right)
	if e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return v65PairResult{Reason: "missing-batch-evidence"}, nil
		}
		return v65PairResult{}, e
	}
	return v65ComparePair(ad.Batch, a, b), nil
}

func v65ComparePair(batch string, a, b v65PairedEvidence) v65PairResult {
	out := v65PairResult{LeftWireBytes: a.WireBytes, RightWireBytes: b.WireBytes}
	switch {
	case !healthToken.MatchString(batch) || a.Batch != batch || b.Batch != batch || a.ID == "" || b.ID == "" || a.ID == b.ID:
		out.Reason = "not-same-batch"
	case a.Identity == "" || a.Identity != b.Identity:
		out.Reason = "different-measurement-scope"
	case a.State != "complete" || b.State != "complete":
		out.Reason = "unfinished-run"
	case a.Started <= 0 || b.Started <= 0 || a.Started > b.Ended || b.Started > a.Ended ||
		a.Started-b.Started > 90 || b.Started-a.Started > 90:
		out.Reason = "non-overlapping-run"
	default:
		out.Latency = v65LatencyDeltas(a.Rows, b.Rows)
		if len(out.Latency) != 18 {
			out.Latency = nil
			out.Reason = "insufficient-comparable-slots"
		} else {
			out.Comparable = true
		}
	}
	return out
}
