package cli

import "testing"

func TestOutputIgnoresFailedWrites(_ *testing.T) {
	outf(failWriter{}, "%s\n", "nobody reads this")
	outln(failWriter{}, "nobody reads this")
}
