package platform

import "testing"

func TestFamily(t *testing.T) {
	for _, tc := range []struct {
		release string
		marker  bool
		want    string
	}{
		{"ID=openwrt", false, "openwrt"},
		{"ID=immortalwrt", true, "openwrt"},
		{"ID=custom\nID_LIKE='openwrt'", false, "openwrt"},
		{"ID=debian", false, "debian"},
		{"ID=ubuntu", false, "debian"},
		{"ID=linuxmint\nID_LIKE=\"ubuntu debian\"", false, "debian"},
		{"ID=custom\nID_LIKE=\"other\tubuntu\"", false, "debian"},
		{"ID=alpine\nNAME=debian\nID_LIKE=notopenwrt", false, ""},
	} {
		if got := family(tc.release, tc.marker); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.release, got, tc.want)
		}
	}
}
