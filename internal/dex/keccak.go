package dex

// Minimal, dependency-free Keccak-256 (the Ethereum variant, which uses legacy
// 0x01 domain padding — distinct from NIST SHA3-256's 0x06). Implemented here so
// the project stays stdlib-only; correctness is pinned by executor_test.go,
// which checks well-known function selectors (e.g. transfer => 0xa9059cbb).

var keccakRC = [24]uint64{
	0x0000000000000001, 0x0000000000008082, 0x800000000000808A, 0x8000000080008000,
	0x000000000000808B, 0x0000000080000001, 0x8000000080008081, 0x8000000000008009,
	0x000000000000008A, 0x0000000000000088, 0x0000000080008009, 0x000000008000000A,
	0x000000008000808B, 0x800000000000008B, 0x8000000000008089, 0x8000000000008003,
	0x8000000000008002, 0x8000000000000080, 0x000000000000800A, 0x800000008000000A,
	0x8000000080008081, 0x8000000000008080, 0x0000000080000001, 0x8000000080008008,
}

var keccakRot = [24]uint{
	1, 3, 6, 10, 15, 21, 28, 36, 45, 55, 2, 14,
	27, 41, 56, 8, 25, 43, 62, 18, 39, 61, 20, 44,
}

var keccakPiln = [24]int{
	10, 7, 11, 17, 18, 3, 5, 16, 8, 21, 24, 4,
	15, 23, 19, 13, 12, 2, 20, 14, 22, 9, 6, 1,
}

func rotl64(x uint64, n uint) uint64 { return (x << n) | (x >> (64 - n)) }

func keccakF1600(a *[25]uint64) {
	for round := 0; round < 24; round++ {
		// Theta
		var c [5]uint64
		for x := 0; x < 5; x++ {
			c[x] = a[x] ^ a[x+5] ^ a[x+10] ^ a[x+15] ^ a[x+20]
		}
		for x := 0; x < 5; x++ {
			d := c[(x+4)%5] ^ rotl64(c[(x+1)%5], 1)
			for y := 0; y < 25; y += 5 {
				a[y+x] ^= d
			}
		}
		// Rho + Pi
		t := a[1]
		for i := 0; i < 24; i++ {
			j := keccakPiln[i]
			tmp := a[j]
			a[j] = rotl64(t, keccakRot[i])
			t = tmp
		}
		// Chi
		for y := 0; y < 25; y += 5 {
			var b [5]uint64
			for x := 0; x < 5; x++ {
				b[x] = a[y+x]
			}
			for x := 0; x < 5; x++ {
				a[y+x] = b[x] ^ ((^b[(x+1)%5]) & b[(x+2)%5])
			}
		}
		// Iota
		a[0] ^= keccakRC[round]
	}
}

// keccak256 returns the 32-byte Ethereum Keccak-256 digest of data.
func keccak256(data []byte) []byte {
	const rate = 136 // 1088-bit rate, 512-bit capacity
	var a [25]uint64

	buf := data
	for len(buf) >= rate {
		absorbBlock(&a, buf[:rate])
		keccakF1600(&a)
		buf = buf[rate:]
	}

	// Multi-rate padding: 0x01 domain bit, then pad10*1 closing with 0x80.
	block := make([]byte, rate)
	copy(block, buf)
	block[len(buf)] ^= 0x01
	block[rate-1] ^= 0x80
	absorbBlock(&a, block)
	keccakF1600(&a)

	out := make([]byte, 32)
	for i := 0; i < 4; i++ {
		putU64LE(out[i*8:], a[i])
	}
	return out
}

func absorbBlock(a *[25]uint64, block []byte) {
	for i := 0; i < len(block)/8; i++ {
		a[i] ^= getU64LE(block[i*8:])
	}
}

func getU64LE(b []byte) uint64 {
	return uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24 |
		uint64(b[4])<<32 | uint64(b[5])<<40 | uint64(b[6])<<48 | uint64(b[7])<<56
}

func putU64LE(b []byte, v uint64) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
	b[4] = byte(v >> 32)
	b[5] = byte(v >> 40)
	b[6] = byte(v >> 48)
	b[7] = byte(v >> 56)
}
