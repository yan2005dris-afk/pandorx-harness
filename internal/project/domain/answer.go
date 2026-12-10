package domain

// Answer is the human's answer to a question of the wizard.
type Answer struct {
	// Option is the letter of the chosen option.
	Option string `json:"option"`

	// Other is what the human wrote, when the chosen option expected it.
	Other string `json:"other,omitempty"`
}
