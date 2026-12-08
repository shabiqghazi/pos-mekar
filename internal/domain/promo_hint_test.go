package domain

import "testing"

func TestBxgyHint(t *testing.T) {
	pr := Promo{Type: "bxgy", BuyQty: 2, FreeQty: 1}
	cases := []struct {
		r    int64
		add  int64
		free bool
		nil_ bool
	}{{1, 2, false, false}, {2, 1, true, false}, {3, 0, false, true}, {4, 2, false, false}, {5, 1, true, false}, {6, 0, false, true}}
	for _, c := range cases {
		h := bxgyHint(c.r, pr)
		if c.nil_ {
			if h != nil {
				t.Fatalf("r=%d: want no hint, got %+v", c.r, h)
			}
			continue
		}
		if h == nil || h.AddQty != c.add || h.Free != c.free {
			t.Fatalf("r=%d: got %+v", c.r, h)
		}
	}
}
