package cliexec_test

import "github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"

// The fakes of this package are copies of this test binary: the copy finds
// its specification next to itself and impersonates the fake.
func init() {
	testfake.ExitIfFake()
}
