package main

import (
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
)

// leaseOf builds the lease a worker holds after claiming job.
func leaseOf(job *jobs.DelegateJob) jobs.Lease {
	return jobs.Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
}
