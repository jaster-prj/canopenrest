package canopenuc

import (
	"testing"

	"github.com/jaster-prj/canopenrest/entities"
)

func TestLSSUniqueNodeIDUsesFullIdentity(t *testing.T) {
	identity := entities.LSSIdentity{
		VendorID:     0xAFFF0000,
		ProductCode:  0x1234,
		Revision:     2,
		SerialNumber: 0x89ABCDEF,
	}

	got := lssUniqueNodeID(identity)
	want := "AFFF0000-00001234-00000002-89ABCDEF"
	if got != want {
		t.Fatalf("lssUniqueNodeID() = %q, want %q", got, want)
	}
}

func TestLSSBitrateIndexes(t *testing.T) {
	for rate, want := range map[int]byte{
		1000000: 0, 800000: 1, 500000: 2, 250000: 3,
		125000: 4, 50000: 5, 20000: 6, 10000: 7,
	} {
		if got := lssBitrateIndex[rate]; got != want {
			t.Errorf("bitrate index for %d = %d, want %d", rate, got, want)
		}
	}
}
