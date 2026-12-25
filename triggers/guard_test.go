package triggers

import "testing"

// One line has one id: other spellings of its number would fill the list of lines switched off without end.
func TestStdLineSpelledOneWay(t *testing.T) {
	for id, want := range map[string]bool{"roast/1": true, "roast/0": true, "death/roast/1": false,
		"roast/01": false, "roast/+1": false, "roast/ 1": false, "roast/-1": false, "roast/99999": false} {
		if StdLine(id) != want {
			t.Errorf("%q: %v", id, !want)
		}
	}
}
