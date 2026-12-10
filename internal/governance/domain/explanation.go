package domain

// ExplanationLevel is how much a role explains.
//
// The bottom of the scale is still an explanation: a decision is always
// explained, with the reason it was taken. What changes is the detail around
// it - the definition of a term, the step by step, the example. The scale
// never reaches silence; it goes from the reason alone to everything
// relevant.
//
// The scale is read against the audience of the role. For a role that speaks
// to a person, the deepest level explains from the beginning and adapts to
// how that person answers. For a role that reports to another agent, the
// deepest level reports everything relevant, step by step: what was found,
// what failed and what was done.
type ExplanationLevel string

const (
	// ExplanationWhy explains the decision and the reason behind it, and
	// stops there. It is the level of the person who knows the domain: they
	// do not need to be told what a modular monolith is, but they do need to
	// know why the infrastructure is the way it is.
	ExplanationWhy ExplanationLevel = "why"

	// ExplanationContext explains the decision and the reason, and adds the
	// definition of a term when it carries meaning. It is the level a role
	// gets when nobody chose one.
	ExplanationContext ExplanationLevel = "context"

	// ExplanationDetailed explains everything relevant, step by step. It
	// costs more tokens and it explains more.
	ExplanationDetailed ExplanationLevel = "detailed"
)

// DefaultExplanationLevel is the level a role gets when nobody chose one.
const DefaultExplanationLevel = ExplanationContext

// Valid reports whether the level is one of the three of the scale.
func (e ExplanationLevel) Valid() bool {
	switch e {
	case ExplanationWhy, ExplanationContext, ExplanationDetailed:
		return true
	}
	return false
}

// Audience is who a role explains to.
type Audience string

const (
	// AudiencePerson is the person using pandorx. The role answers to the
	// human, and its level follows how much that person knows.
	AudiencePerson Audience = "person"

	// AudienceAgent is another agent: the role reports to the agent that
	// delegated it, and its level follows what that agent needs to decide.
	AudienceAgent Audience = "agent"
)

// DefaultAudience is the audience of a role that does not name one: the
// person. A role that reports to an agent has to say so.
const DefaultAudience = AudiencePerson

// Valid reports whether the audience is one of the two.
func (a Audience) Valid() bool {
	switch a {
	case AudiencePerson, AudienceAgent:
		return true
	}
	return false
}
