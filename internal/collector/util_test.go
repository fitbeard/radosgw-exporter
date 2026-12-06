package collector

import "testing"

func TestDerefHelpers(t *testing.T) {
	u := uint64(42)
	if got := derefU64(&u); got != 42 {
		t.Errorf("derefU64(&42) = %v", got)
	}
	if got := derefU64(nil); got != 0 {
		t.Errorf("derefU64(nil) = %v, want 0", got)
	}

	i := int64(-1)
	if got := derefI64(&i); got != -1 {
		t.Errorf("derefI64(&-1) = %v", got)
	}
	if got := derefI64(nil); got != 0 {
		t.Errorf("derefI64(nil) = %v, want 0", got)
	}

	n := 7
	if got := derefInt(&n); got != 7 {
		t.Errorf("derefInt(&7) = %v", got)
	}
}

func TestBoolHelpers(t *testing.T) {
	tr := true
	fa := false
	if got := boolToFloat(&tr); got != 1 {
		t.Errorf("boolToFloat(true) = %v", got)
	}
	if got := boolToFloat(&fa); got != 0 {
		t.Errorf("boolToFloat(false) = %v", got)
	}
	if got := boolToFloat(nil); got != 0 {
		t.Errorf("boolToFloat(nil) = %v", got)
	}
	if got := b2f(true); got != 1 {
		t.Errorf("b2f(true) = %v", got)
	}
}
