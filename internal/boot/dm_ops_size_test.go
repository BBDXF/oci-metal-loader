package boot

import "testing"

func TestOriginBytes(t *testing.T) {
	const G = int64(1) << 30
	for _, c := range []struct{ base, want, exp int64 }{
		{3 * G, 20 * G, 20 * G},
		{3*G + 12345, 20 * G, 20 * G},
		{30 * G, 20 * G, 30 * G},
		{3 * G, 0, 3 * G},
		{20 * G, 20 * G, 20 * G},
		{3 * G, 20*G + 1000, 20 * G},
	} {
		if got := OriginBytes(c.base, c.want); got != c.exp {
			t.Errorf("OriginBytes(%d,%d)=%d want %d", c.base, c.want, got, c.exp)
		}
	}
}
