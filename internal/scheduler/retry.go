package scheduler

import "taskt110-gosched/internal/model"

// retryable reports whether a run's terminal status allows another attempt:
// only failed or orphaned runs may be retried. Succeeded/running/pending runs
// are not retryable.
func retryable(status model.RunStatus) bool {
	return status == model.RunFailed || status == model.RunOrphaned
}

// CanRetry reports whether another attempt is allowed for a run given the
// task's max_retries budget. The run must be in a retryable status (failed or
// orphaned) and still have budget: attempt is 1-based, so a run with attempt N
// may be retried while N <= max_retries.
func CanRetry(task *model.Task, run *model.Run) bool {
	return retryable(run.Status) && run.Attempt <= task.MaxRetries
}

// BackoffMillis returns the suggested backoff in milliseconds before the next
// attempt: 1s, 2s, 4s, ... capped at 60s. It is purely advisory; the engine
// executes retries eagerly on recovery/manual retry.
func BackoffMillis(attempt int) int64 {
	b := int64(1000) << uint(attempt-1) // 1s, 2s, 4s, 8s ...
	if b > 60000 {
		b = 60000
	}
	return b
}
