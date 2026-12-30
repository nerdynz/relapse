package main

import (
	"image"

	"github.com/egoist/mygo"
)

type ScreenWindow struct {
	AppName    string             `json:"appName" db:"app_name"`
	Title      string             `json:"title" db:"-"`
	IsOnScreen bool               `json:"windowIsOnScreen" db:"-"`
	Layer      int                `json:"layer" db:"-"`
	Pid        int                `json:"pid" db:"-"`
	Bounds     ScreenWindowBounds `json:"bounds" db:"-"`
}

type ScreenWindowBounds struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Height int `json:"height"`
	Width  int `json:"width"`
}

func (swb ScreenWindowBounds) ToRectangle() image.Rectangle {
	return image.Rectangle{
		Min: image.Point{
			X: int(swb.X),
			Y: int(swb.Y),
		},
		Max: image.Point{
			X: int(swb.X) + int(swb.Width),
			Y: int(swb.Y) + int(swb.Height),
		},
	}
}

// getScreens returns where the displays are on the desktop, in points, the
// primary one first.
func getScreens() []image.Rectangle { return displayRects(mygo.Screen.Displays()) }

func displayRects(displays []mygo.Display) []image.Rectangle {
	screens := make([]image.Rectangle, 0, len(displays))
	for _, d := range displays {
		b := d.Bounds
		screens = append(screens, image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height))
	}
	return screens
}
