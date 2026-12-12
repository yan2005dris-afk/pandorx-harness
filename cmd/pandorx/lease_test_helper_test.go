package main

import (
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// leaseOf builds the lease a worker holds after claiming job.
func leaseOf(job *project.DelegateJob) delegate_jobs.Lease {
	return delegate_jobs.Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
}
