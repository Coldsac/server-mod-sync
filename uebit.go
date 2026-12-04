package main

// Bit packing matches Unreal's FBitWriter: the first bit written is the low
// bit of the first byte.
type bitBuf struct {
	data []byte
	n    int
}

func (b *bitBuf) writeBit(v uint) {
	if b.n%8 == 0 {
		b.data = append(b.data, 0)
	}
	if v&1 == 1 {
		b.data[b.n/8] |= 1 << (uint(b.n) % 8)
	}
	b.n++
}

func (b *bitBuf) writeBits(v uint64, n int) {
	for i := 0; i < n; i++ {
		b.writeBit(uint((v >> uint(i)) & 1))
	}
}

func (b *bitBuf) writeBytes(p []byte) {
	for _, c := range p {
		b.writeBits(uint64(c), 8)
	}
}

func (b *bitBuf) bytes() []byte {
	if b.n == 0 {
		return nil
	}
	out := make([]byte, (b.n+7)/8)
	copy(out, b.data)
	return out
}

type bitReader struct {
	data []byte
	n    int
	err  bool
}

func newBitReader(p []byte) *bitReader {
	return &bitReader{data: p}
}

func (r *bitReader) bitsLeft() int {
	return len(r.data)*8 - r.n
}

func (r *bitReader) readBit() uint {
	if r.n/8 >= len(r.data) {
		r.err = true
		return 0
	}
	v := uint((r.data[r.n/8] >> (uint(r.n) % 8)) & 1)
	r.n++
	return v
}

func (r *bitReader) readBits(n int) uint64 {
	var v uint64
	for i := 0; i < n; i++ {
		v |= uint64(r.readBit()) << uint(i)
	}
	return v
}

func (r *bitReader) readBytes(n int) []byte {
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = byte(r.readBits(8))
	}
	return out
}
