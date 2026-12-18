package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// AnswerSurface names the interface that delivered a human answer.
type AnswerSurface string

const (
	AnswerSurfaceCLI    AnswerSurface = "cli"
	AnswerSurfaceStdio  AnswerSurface = "stdio"
	AnswerSurfaceBroker AnswerSurface = "broker"
	AnswerSurfaceTool   AnswerSurface = "tool"
)

// InputCheckpointIdentity is the immutable key of one pause: job, step and the
// canonical hash of the full typed question. A new pause is a new identity.
type InputCheckpointIdentity struct {
	JobID        string
	StepID       string
	QuestionHash string
}

// CheckpointID is the opaque durable key commands name.
func (i InputCheckpointIdentity) CheckpointID() string {
	sum := sha256.Sum256([]byte(i.JobID + "\x00" + i.StepID + "\x00" + i.QuestionHash))
	return hex.EncodeToString(sum[:])
}

// TypedQuestion reconstructs the question recorded on the job row.
func (j DelegateJob) TypedQuestion() sdomain.InputQuestion {
	return sdomain.InputQuestion{Question: j.Question, Options: j.Options, MultiSelect: j.MultiSelect}
}

// QuestionDetailsJSON is the canonical typed-question payload of the pause, or
// "" when it carried only text; it is what the answer CAS compares.
func (j DelegateJob) QuestionDetailsJSON() (string, error) {
	if !j.HasInputCheckpoint {
		return "", nil
	}
	raw, err := json.Marshal(j.TypedQuestion())
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// NewInputCheckpointIdentity derives the immutable key of a pause from the
// job, the effective step and the full typed question.
func NewInputCheckpointIdentity(jobID, stepID string, question sdomain.InputQuestion) (InputCheckpointIdentity, error) {
	raw, err := json.Marshal(question)
	if err != nil {
		return InputCheckpointIdentity{}, err
	}
	sum := sha256.Sum256(raw)
	return InputCheckpointIdentity{JobID: jobID, StepID: stepID, QuestionHash: hex.EncodeToString(sum[:])}, nil
}

// InputCheckpointIdentityOf derives the identity from the durable job row.
func InputCheckpointIdentityOf(job DelegateJob) (InputCheckpointIdentity, error) {
	return NewInputCheckpointIdentity(job.ID, job.StepID, job.TypedQuestion())
}

// AnswerDigest is the canonical digest of one answer text.
func AnswerDigest(answer string) string {
	sum := sha256.Sum256([]byte(answer))
	return hex.EncodeToString(sum[:])
}

// DeriveAnswerCommandID is the default command key of an answer: the
// checkpoint identity plus the answer digest. A retry of the same command
// reuses it; a different answer or checkpoint does not.
func DeriveAnswerCommandID(identity InputCheckpointIdentity, answer string) string {
	sum := sha256.Sum256([]byte(identity.CheckpointID() + "\x00" + AnswerDigest(answer)))
	return hex.EncodeToString(sum[:])
}

// CheckpointAnswerDetail is the bounded audit payload of one human answer: the
// checkpoint identity, the command id, the digest and who answered, never the
// answer text.
type CheckpointAnswerDetail struct {
	CheckpointID string        `json:"checkpoint_id"`
	CommandID    string        `json:"command_id"`
	AnswerDigest string        `json:"answer_digest"`
	AnsweredBy   string        `json:"answered_by"`
	Surface      AnswerSurface `json:"surface"`
	AnsweredAt   time.Time     `json:"answered_at"`
}

// NewCheckpointAnswerDetail digests one answer without keeping its text.
func NewCheckpointAnswerDetail(identity InputCheckpointIdentity, commandID, answer, answeredBy string, surface AnswerSurface, at time.Time) CheckpointAnswerDetail {
	return CheckpointAnswerDetail{
		CheckpointID: identity.CheckpointID(),
		CommandID:    commandID,
		AnswerDigest: AnswerDigest(answer),
		AnsweredBy:   answeredBy,
		Surface:      surface,
		AnsweredAt:   at.UTC(),
	}
}

// JSON encodes the audit payload stored with the answer event.
func (d CheckpointAnswerDetail) JSON() string {
	raw, _ := json.Marshal(d)
	return string(raw)
}
