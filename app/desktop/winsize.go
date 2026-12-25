package main

// The app window's size (nixny, 24.12.): the player drags it freely, but only between a smallest and a largest size
// in which nothing breaks and the pages stay easy to use. It opens in the standard size at every start, so no size
// is remembered and nobody stays stuck with a bad one; the bar with three fixed sizes (22.12.) is gone with that.
//
// Page areas in pixels at 100 %, measured with the app's pages and the assistant: narrower than 760 px the menu above
// the page is cut off for a player in a crew (its eight entries need 737 px in German), lower than 520 px the
// assistant's steps have too little room. In a large window the content grows to 1180 px and stays in the middle
// (crew.css), so nothing stretches; 2560 × 1440 is the largest size the pages were looked at. The dashboard's window
// has its own size.
const (
	appStdW, appStdH = 1000, 720
	appMinW, appMinH = 760, 520
	appMaxW, appMaxH = 2560, 1440
)
