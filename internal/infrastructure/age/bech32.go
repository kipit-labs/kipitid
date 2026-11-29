package age

// age's bech32 is internal: this is the encoding half of BIP-173, enough to turn 32 key bytes into the
// AGE-SECRET-KEY-1… string age parses.

const bech32Charset = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

// bech32Encode encodes data under hrp, which must be lowercase ASCII.
func bech32Encode(hrp string, data []byte) string {
	var values []byte // data regrouped from 8-bit bytes to 5-bit values, the last one zero-padded
	var acc, bits uint32
	for _, b := range data {
		acc = acc<<8 | uint32(b)
		for bits += 8; bits >= 5; bits -= 5 {
			values = append(values, byte(acc>>(bits-5)&31))
		}
	}
	if bits > 0 {
		values = append(values, byte(acc<<(5-bits)&31))
	}
	// The checksum is over hrp's high bits, a zero, its low bits, the values and six zeros.
	var check []byte
	for i := range len(hrp) {
		check = append(check, hrp[i]>>5)
	}
	check = append(check, 0)
	for i := range len(hrp) {
		check = append(check, hrp[i]&31)
	}
	mod := bech32Polymod(append(append(check, values...), 0, 0, 0, 0, 0, 0)) ^ 1
	out := []byte(hrp + "1")
	for _, v := range values {
		out = append(out, bech32Charset[v])
	}
	for i := range 6 {
		out = append(out, bech32Charset[mod>>(5*(5-i))&31])
	}
	return string(out)
}

func bech32Polymod(values []byte) uint32 {
	gen := [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	chk := uint32(1)
	for _, v := range values {
		top := chk >> 25
		chk = (chk&0x1ffffff)<<5 ^ uint32(v)
		for i := range 5 {
			if top>>i&1 == 1 {
				chk ^= gen[i]
			}
		}
	}
	return chk
}
