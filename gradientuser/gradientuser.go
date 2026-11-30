package main

import (
	"errors"
	"log"
	"os"

	svg "github.com/ajstarks/svgo"
)

// gradientuser demonstrates canvas-coordinate (userSpaceOnUse) gradients
// shared by shapes of different sizes, with a skewed gradient and the three
// spread methods.
func main() {
	w, h := 640, 360
	c := svg.New(os.Stdout)
	c.Start(w, h)
	c.Title("Canvas-coordinate gradients")
	c.Rect(0, 0, w, h, "fill:white")

	c.Def()
	// One canvas-space ramp used by both rectangles below.
	must(c.LinearGradientUser("ramp", 0, 0, float64(w), 0, []svg.GradientStop{
		{Offset: 0, Color: "#ff0000", Opacity: 1},
		{Offset: 50, Color: "#ffff00", Opacity: 1},
		{Offset: 100, Color: "#00ff00", Opacity: 1},
	}, nil, svg.SpreadPad))

	// A skewed gradient: shear x by y, so the bands run diagonally.
	must(c.LinearGradientUser("skew", 0, 0, float64(w), 0, []svg.GradientStop{
		{Offset: 0, Color: "#0000ff", Opacity: 1},
		{Offset: 100, Color: "#ff00ff", Opacity: 1},
	}, &svg.Affine{A: 1, C: 0.5, D: 1}, svg.SpreadReflect))

	must(c.RadialGradientUser("glow", float64(w)/2, 250, 140, float64(w)/2, 250, []svg.GradientStop{
		{Offset: 0, Color: "#ffffff", Opacity: 1},
		{Offset: 60, Color: "#ffff00", Opacity: 0.8},
		{Offset: 100, Color: "#000000", Opacity: 0},
	}, nil, svg.SpreadPad))
	c.DefEnd()

	c.Rect(0, 0, 300, 60, "fill:url(#ramp)")
	c.Rect(0, 70, 600, 60, "fill:url(#ramp)")
	c.Rect(20, 150, 600, 80, "fill:url(#skew)")
	c.Circle(w/2, 250, 120, "fill:url(#glow)")
	c.End()
}

func must(err error) {
	if err != nil {
		var ge *svg.GradientError
		if errors.As(err, &ge) {
			log.Fatalf("gradient %q rejected: %v", ge.ID, err)
		}
		log.Fatal(err)
	}
}
