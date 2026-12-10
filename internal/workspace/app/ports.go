package app

// Initializer creates the .pandorx/ tree in a project directory.
type Initializer interface {
	Initialize(dir string) error
}
