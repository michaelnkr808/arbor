package scenario

import "testing"

func TestTheCursorMovesOnlyWhenItsRowDoes(t *testing.T) {
	row := "│▎F ○ bright-birch                                              idle ││ Pause 1 agent of proj?\n"
	other := "│ J ○ hd                                                        idle ││\n"
	asking := "│ proj ││\n" + row + other + " none need you   Esc closes   y pauses all   n cancels   : more"
	closed := "│ proj ││\n" + row + other + " none need you   ↵ open   r reply   b branch   u fold   ? keys   ~ home   : more"
	moved := "│▎proj ││\n" + "│ F ○ bright-birch                                              idle ││\n" + other + " none need you   ↵ jump to its agent   c start   ? keys"
	if bottomAndCursor(asking) == bottomAndCursor(closed) {
		t.Fatal("the screens differ only in the bottom line; the test needs them to")
	}
	if cursorIndex(asking) != cursorIndex(closed) {
		t.Errorf("a question closing moved the cursor: %d then %d", cursorIndex(asking), cursorIndex(closed))
	}
	if cursorIndex(closed) == cursorIndex(moved) {
		t.Errorf("k onto the heading did not move the cursor: %d", cursorIndex(moved))
	}
	if !questionOpen(asking) || questionOpen(closed) || questionOpen(moved) {
		t.Errorf("questionOpen: asking %v, closed %v, moved %v", questionOpen(asking), questionOpen(closed), questionOpen(moved))
	}
	if !questionOpen(" Pause bright-birch? y/n (commits its changes; the folder and branch stay)") {
		t.Error("a y/n question on the bottom line is not seen as open")
	}
	if cursorIndex("│ proj ││\n│ F ○ a  idle ││") != -1 {
		t.Error("a list with no cursor mark has a cursor")
	}
}
