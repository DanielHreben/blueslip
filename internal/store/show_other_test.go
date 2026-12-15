//go:build !darwin

package store

import "testing"

func TestShowNamesTheLog(t *testing.T) {
	f := newTestFiles(t)
	wantErr(t, f.Show(), f.log)
}
