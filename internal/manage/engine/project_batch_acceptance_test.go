//go:build acceptance

package engine_test

// With -tags acceptance the crash matrix of project batches tries a crash
// before and after every single write, not a sample of them.
func init() { crashMatrixStride = 1 }
