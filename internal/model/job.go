package model

import "time"

// JobStatus is the lifecycle of a dispatched worker run.
type JobStatus string

const (
	JobQueued   JobStatus = "queued"
	JobRunning  JobStatus = "running"
	JobDone     JobStatus = "done"
	JobFailed   JobStatus = "failed"
	JobCanceled JobStatus = "canceled"
)

// JobMode says whether the worker may edit the working tree.
type JobMode string

const (
	JobRead  JobMode = "read"
	JobWrite JobMode = "write"
)

// Job is one handoff from the lead agent to a worker CLI.
type Job struct {
	ID                string     `json:"id"`
	Agent             string     `json:"agent"`
	Binary            string     `json:"binary,omitempty"`
	Prompt            string     `json:"prompt"`
	Mode              JobMode    `json:"mode"`
	Status            JobStatus  `json:"status"`
	TaskID            string     `json:"taskId"`
	WorkDir           string     `json:"workDir"`
	PID               int        `json:"pid,omitempty"`
	RunnerPID         int        `json:"runnerPid,omitempty"`
	ExitCode          *int       `json:"exitCode,omitempty"`
	Error             string     `json:"error,omitempty"`
	ReadOnlyViolation bool       `json:"readOnlyViolation,omitempty"`
	CreatedBy         string     `json:"createdBy"`
	CreatedAt         time.Time  `json:"createdAt"`
	StartedAt         *time.Time `json:"startedAt,omitempty"`
	FinishedAt        *time.Time `json:"finishedAt,omitempty"`
}

// NewJob creates a queued job.
func NewJob(agent, prompt, workDir, author string, mode JobMode) *Job {
	return &Job{
		ID:        "job-" + GenerateID(),
		Agent:     agent,
		Prompt:    prompt,
		Mode:      mode,
		Status:    JobQueued,
		WorkDir:   workDir,
		CreatedBy: author,
		CreatedAt: time.Now().UTC(),
	}
}

// Terminal reports whether the job will not change state again.
func (j *Job) Terminal() bool {
	switch j.Status {
	case JobDone, JobFailed, JobCanceled:
		return true
	default:
		return false
	}
}
