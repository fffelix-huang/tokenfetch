package antigravity

import "google.golang.org/protobuf/encoding/protowire"

// msg is an undecoded protobuf message. Antigravity ships no .proto, so
// fields are read by number with wire-level primitives only.
type msg []byte

// each calls fn for every field of m; false if m is not valid wire data.
func (m msg) each(fn func(num protowire.Number, typ protowire.Type, v []byte)) bool {
	b := []byte(m)
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return false
		}
		b = b[n:]
		n = protowire.ConsumeFieldValue(num, typ, b)
		if n < 0 {
			return false
		}
		v := b[:n]
		if typ == protowire.BytesType {
			v, _ = protowire.ConsumeBytes(v)
		}
		fn(num, typ, v)
		b = b[n:]
	}
	return true
}

// bytes returns the first length-delimited field num.
func (m msg) bytes(num protowire.Number) []byte {
	all := m.repeated(num)
	if len(all) == 0 {
		return nil
	}
	return all[0]
}

func (m msg) sub(num protowire.Number) msg    { return msg(m.bytes(num)) }
func (m msg) str(num protowire.Number) string { return string(m.bytes(num)) }

// repeated returns every length-delimited field num, in order.
func (m msg) repeated(num protowire.Number) [][]byte {
	var out [][]byte
	m.each(func(n protowire.Number, t protowire.Type, v []byte) {
		if n == num && t == protowire.BytesType {
			out = append(out, v)
		}
	})
	return out
}

// uint returns the first varint field num (0 if absent).
func (m msg) uint(num protowire.Number) uint64 {
	var out uint64
	found := false
	m.each(func(n protowire.Number, t protowire.Type, v []byte) {
		if !found && n == num && t == protowire.VarintType {
			out, _ = protowire.ConsumeVarint(v)
			found = true
		}
	})
	return out
}

func (m msg) valid() bool { return m.each(func(protowire.Number, protowire.Type, []byte) {}) }
