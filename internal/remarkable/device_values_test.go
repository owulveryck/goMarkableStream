package remarkable

import "testing"

// The numeric values of the device models are stable: a new model is appended,
// never inserted, so nothing that stored or compared a value changes meaning.
func TestDeviceModelValuesAreStable(t *testing.T) {
	want := map[DeviceModel]struct {
		value int
		name  string
	}{
		UnknownDevice:      {0, "UnknownDevice"},
		Remarkable2:        {1, "Remarkable2"},
		RemarkablePaperPro: {2, "RemarkablePaperPro"},
		Remarkable1:        {3, "Remarkable1"},
	}
	for model, w := range want {
		if int(model) != w.value {
			t.Errorf("%s = %d, want %d", w.name, int(model), w.value)
		}
		if model.String() != w.name {
			t.Errorf("DeviceModel(%d).String() = %q, want %q", int(model), model.String(), w.name)
		}
	}
}
