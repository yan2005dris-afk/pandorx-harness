package domain

// HomeDirName is the directory that holds the home-scoped state of pandorx:
// the machine-scoped capability catalog and the delegation policy of the
// machine. It is shared so the two never drift apart.
const HomeDirName = ".pandorx"
