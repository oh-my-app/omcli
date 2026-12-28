package sidecar

import "testing"

func TestSelection(t *testing.T) {
	ds := []device{{"Desk iPad", 1}, {"Travel", 2}}
	for _, tc := range []struct {
		n          int
		request    []string
		disconnect bool
		code       int
		id         uintptr
	}{
		{0, nil, false, 2, 0}, {0, nil, true, 0, 0}, {1, nil, false, 0, 1}, {1, nil, true, 0, 1},
		{2, nil, false, 3, 0}, {2, nil, true, 3, 0}, {2, []string{"TRAVEL"}, true, 0, 2}, {1, []string{"other"}, false, 3, 0},
	} {
		d, code, _ := selectDevice(ds[:tc.n], tc.request, tc.disconnect)
		if d.id != tc.id || code != tc.code {
			t.Errorf("selection %+v: %v, %v", tc, d, code)
		}
	}
}
