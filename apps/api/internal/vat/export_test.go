package vat

// SetChunkSize sets the invoices per Coretax file and returns a restore func.
func SetChunkSize(n int) func() {
	old := chunkSize
	chunkSize = n
	return func() { chunkSize = old }
}
