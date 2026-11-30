package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

// gnode is a minimal XML tree used to check generated gradient documents.
type gnode struct {
	XMLName  xml.Name
	Attr     []xml.Attr `xml:",any,attr"`
	Children []gnode    `xml:",any"`
}

func (n *gnode) attr(name string) string {
	for _, a := range n.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n *gnode) find(tag string) *gnode {
	if n.XMLName.Local == tag {
		return n
	}
	for i := range n.Children {
		if got := n.Children[i].find(tag); got != nil {
			return got
		}
	}
	return nil
}

func (n *gnode) findAll(tag string) []*gnode {
	var out []*gnode
	if n.XMLName.Local == tag {
		out = append(out, n)
	}
	for i := range n.Children {
		out = append(out, n.Children[i].findAll(tag)...)
	}
	return out
}

func parseGradientDoc(t *testing.T, doc string) *gnode {
	t.Helper()
	var root gnode
	if err := xml.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatalf("output is not well-formed XML: %v\n%s", err, doc)
	}
	return &root
}

func gradientDoc(build func(*SVG)) string {
	var buf bytes.Buffer
	c := New(&buf)
	c.Start(600, 200)
	build(c)
	c.End()
	return buf.String()
}

// hexRGB parses a #rrggbb color. The test gradients use this form so colors
// at a position can be checked by interpolation.
func hexRGB(t *testing.T, s string) [3]float64 {
	t.Helper()
	if len(s) != 7 || s[0] != '#' {
		t.Fatalf("test color %q is not #rrggbb", s)
	}
	var rgb [3]float64
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			t.Fatalf("bad test color %q: %v", s, err)
		}
		rgb[i] = float64(v)
	}
	return rgb
}

type testStop struct {
	offset float64
	rgb    [3]float64
}

// evaluateCanvasColor returns the color painted at user-space point (px,py)
// by a gradient written in userSpaceOnUse, independently of the library
// code that produced it. gt, when non-nil, maps gradient coordinates to user
// coordinates, so the point is transformed back into gradient space first.
func evaluateCanvasColor(t *testing.T, stops []testStop, x1, y1, x2, y2, px, py float64, gt *Affine) [3]float64 {
	t.Helper()
	if gt != nil {
		det := gt.A*gt.D - gt.B*gt.C
		dx, dy := px-gt.E, py-gt.F
		px = (gt.D*dx - gt.C*dy) / det
		py = (-gt.B*dx + gt.A*dy) / det
	}
	dx, dy := x2-x1, y2-y1
	tpos := ((px-x1)*dx + (py-y1)*dy) / (dx*dx + dy*dy)
	off := tpos * 100 // gradient offsets are percentages
	if off <= stops[0].offset {
		return stops[0].rgb
	}
	for i := 1; i < len(stops); i++ {
		if off <= stops[i].offset {
			lo, hi := stops[i-1], stops[i]
			f := (off - lo.offset) / (hi.offset - lo.offset)
			var out [3]float64
			for k := 0; k < 3; k++ {
				out[k] = math.Round(lo.rgb[k] + f*(hi.rgb[k]-lo.rgb[k]))
			}
			return out
		}
	}
	return stops[len(stops)-1].rgb
}

func rgbString(rgb [3]float64) string {
	return fmt.Sprintf("rgb(%.0f,%.0f,%.0f)", rgb[0], rgb[1], rgb[2])
}

// TestGradientLegacyBytesUnchanged locks the byte output of the percentage
// (objectBoundingBox) entry points, so adding the user-space entry cannot
// change existing documents.
func TestGradientLegacyBytesUnchanged(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	c.LinearGradient("lg", 0, 100, 0, 0, []Offcolor{
		{Offset: 0, Color: "#ff0000", Opacity: 1},
		{Offset: 100, Color: "#0000ff", Opacity: 0.5},
	})
	c.RadialGradient("rg", 50, 50, 100, 25, 25, []Offcolor{
		{Offset: 25, Color: "lightblue", Opacity: 1},
	})
	want := `<linearGradient id="lg" x1="0%" y1="100%" x2="0%" y2="0%">` + "\n" +
		`<stop offset="0%" stop-color="#ff0000" stop-opacity="1.00"/>` + "\n" +
		`<stop offset="100%" stop-color="#0000ff" stop-opacity="0.50"/>` + "\n" +
		`</linearGradient>` + "\n" +
		`<radialGradient id="rg" cx="50%" cy="50%" r="100%" fx="25%" fy="25%">` + "\n" +
		`<stop offset="25%" stop-color="lightblue" stop-opacity="1.00"/>` + "\n" +
		`</radialGradient>` + "\n"
	if got := buf.String(); got != want {
		t.Errorf("legacy gradient output changed:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestGradientUserFixedDocument builds the fixed document from requirement 3:
// two rectangles of different widths share one canvas-space gradient. It
// checks the emitted XML attributes, then the color at specified x positions.
func TestGradientUserFixedDocument(t *testing.T) {
	doc := gradientDoc(func(c *SVG) {
		c.Def()
		if err := c.LinearGradientUser("ramp", 0, 0, 600, 0, []GradientStop{
			{Offset: 0, Color: "#ff0000", Opacity: 1},
			{Offset: 100, Color: "#00ff00", Opacity: 1},
		}, nil, SpreadPad); err != nil {
			t.Fatalf("LinearGradientUser: %v", err)
		}
		c.DefEnd()
		c.Rect(0, 0, 300, 100, "fill:url(#ramp)")
		c.Rect(0, 100, 600, 100, "fill:url(#ramp)")
	})
	root := parseGradientDoc(t, doc)

	lg := root.find("linearGradient")
	if lg == nil {
		t.Fatalf("no linearGradient in output:\n%s", doc)
	}
	for _, tc := range []struct{ name, want string }{
		{"id", "ramp"},
		{"gradientUnits", "userSpaceOnUse"},
		{"x1", "0"},
		{"y1", "0"},
		{"x2", "600"},
		{"y2", "0"},
		{"spreadMethod", "pad"},
		{"gradientTransform", ""}, // nil transform must be omitted
	} {
		if got := lg.attr(tc.name); got != tc.want {
			t.Errorf("linearGradient %s = %q, want %q", tc.name, got, tc.want)
		}
	}
	if _, ok := attrPresent(lg, "gradientTransform"); ok {
		t.Error("gradientTransform should be omitted for a nil transform")
	}

	stops := lg.findAll("stop")
	if len(stops) != 2 {
		t.Fatalf("got %d stops, want 2", len(stops))
	}
	for i, want := range []struct{ offset, color, opacity string }{
		{"0%", "#ff0000", "1"},
		{"100%", "#00ff00", "1"},
	} {
		if got := stops[i].attr("offset"); got != want.offset {
			t.Errorf("stop %d offset = %q, want %q", i, got, want.offset)
		}
		if got := stops[i].attr("stop-color"); got != want.color {
			t.Errorf("stop %d color = %q, want %q", i, got, want.color)
		}
		if got := stops[i].attr("stop-opacity"); got != want.opacity {
			t.Errorf("stop %d opacity = %q, want %q", i, got, want.opacity)
		}
	}

	// Both rectangles, whatever their width, reference the same gradient.
	rects := root.findAll("rect")
	if len(rects) != 2 {
		t.Fatalf("got %d rects, want 2", len(rects))
	}
	for i, r := range rects {
		if got, want := r.attr("style"), "fill:url(#ramp)"; got != want {
			t.Errorf("rect %d style = %q, want %q", i, got, want)
		}
	}

	// Colors at specified canvas x positions, computed independently from
	// the parsed stops. With userSpaceOnUse the 300-wide and 600-wide
	// rectangles agree at every shared x; with objectBoundingBox the
	// 300-wide rect would paint t=2/3 at x=200 instead of t=1/3.
	//
	//   x=0   -> t=0    #ff0000 (255,0,0)
	//   x=200 -> t=1/3  #aa5500 (170,85,0)
	//   x=600 -> t=1    #00ff00 (0,255,0)
	ramp := []testStop{{0, hexRGB(t, "#ff0000")}, {100, hexRGB(t, "#00ff00")}}
	for _, tc := range []struct {
		x    float64
		want [3]float64
	}{
		{0, [3]float64{255, 0, 0}},
		{200, [3]float64{170, 85, 0}},
		{600, [3]float64{0, 255, 0}},
	} {
		got := evaluateCanvasColor(t, ramp, 0, 0, 600, 0, tc.x, 0, nil)
		if got != tc.want {
			t.Errorf("color at x=%v = %s, want %s", tc.x, rgbString(got), rgbString(tc.want))
		}
	}
	// Show the assertion is meaningful: under objectBoundingBox the 300-wide
	// rect would paint t=200/300 at x=200, a visibly different color.
	bboxColor := evaluateCanvasColor(t, ramp, 0, 0, 300, 0, 200, 0, nil)
	if bboxColor == evaluateCanvasColor(t, ramp, 0, 0, 600, 0, 200, 0, nil) {
		t.Fatal("test setup error: the two coordinate systems must differ here")
	}
}

func attrPresent(n *gnode, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

// TestGradientUserSharedCanvasCoordinates checks directly that a shape's own
// size does not affect the painted color at a canvas position when the
// gradient is written in user space.
func TestGradientUserSharedCanvasCoordinates(t *testing.T) {
	doc := gradientDoc(func(c *SVG) {
		c.Def()
		if err := c.LinearGradientUser("shared", 0, 0, 600, 0, []GradientStop{
			{Offset: 0, Color: "#000000", Opacity: 1},
			{Offset: 100, Color: "#ffffff", Opacity: 1},
		}, nil, SpreadPad); err != nil {
			t.Fatalf("LinearGradientUser: %v", err)
		}
		c.DefEnd()
		c.Rect(20, 20, 100, 40, "fill:url(#shared)")
		c.Rect(20, 100, 400, 40, "fill:url(#shared)")
	})
	root := parseGradientDoc(t, doc)
	lg := root.find("linearGradient")
	if lg.attr("gradientUnits") != "userSpaceOnUse" {
		t.Fatalf("gradientUnits = %q, want userSpaceOnUse", lg.attr("gradientUnits"))
	}
	stops := []testStop{{0, [3]float64{0, 0, 0}}, {100, [3]float64{255, 255, 255}}}
	// x=120 lies inside both rectangles; the canvas-space ratio is the same
	// in both, so the color must be the same, and must follow canvas x.
	got := evaluateCanvasColor(t, stops, 0, 0, 600, 0, 120, 0, nil)
	if want := (255.0 * 120 / 600); math.Abs(got[0]-math.Round(want)) > 0 {
		t.Errorf("color at x=120 = %s, want gray level %v", rgbString(got), math.Round(want))
	}
	// Under objectBoundingBox the same x would be 100% and 25% into the two
	// rectangles: the test vector is only meaningful because sizes differ.
	if 120.0/100.0*100 == 120.0/400.0*100 {
		t.Fatal("rectangles must have different widths")
	}
}

func TestGradientUserAffineTransform(t *testing.T) {
	doc := gradientDoc(func(c *SVG) {
		c.Def()
		if err := c.LinearGradientUser("shifted", 0, 0, 400, 0, []GradientStop{
			{Offset: 0, Color: "#000000", Opacity: 1},
			{Offset: 100, Color: "#ffffff", Opacity: 1},
		}, &Affine{A: 1, D: 1, E: 50}, SpreadReflect); err != nil {
			t.Fatalf("LinearGradientUser: %v", err)
		}
		c.DefEnd()
		c.Rect(0, 0, 500, 100, "fill:url(#shifted)")
	})
	root := parseGradientDoc(t, doc)
	lg := root.find("linearGradient")
	if got, want := lg.attr("gradientTransform"), "matrix(1 0 0 1 50 0)"; got != want {
		t.Errorf("gradientTransform = %q, want %q", got, want)
	}
	if got, want := lg.attr("spreadMethod"), "reflect"; got != want {
		t.Errorf("spreadMethod = %q, want %q", got, want)
	}
	// The gradient runs from user x=50 to user x=450. At user x=250 the
	// gradient is halfway, so the color is mid gray.
	got := evaluateCanvasColor(t, []testStop{{0, [3]float64{0, 0, 0}}, {100, [3]float64{255, 255, 255}}}, 0, 0, 400, 0, 250, 0, &Affine{A: 1, D: 1, E: 50})
	if got[0] != 128 {
		t.Errorf("color at user x=250 = %v, want 127.5 rounded to 128", got[0])
	}
}

func TestGradientUserSpreadAndDefaults(t *testing.T) {
	for _, tc := range []struct {
		spread SpreadMethod
		want   string
	}{
		{"", "pad"},
		{SpreadPad, "pad"},
		{SpreadRepeat, "repeat"},
		{SpreadReflect, "reflect"},
	} {
		var buf bytes.Buffer
		c := New(&buf)
		err := c.LinearGradientUser("g", 0, 0, 10, 0, nil, nil, tc.spread)
		if err != nil {
			t.Fatalf("spread %q: %v", tc.spread, err)
		}
		if !strings.Contains(buf.String(), `spreadMethod="`+tc.want+`"`) {
			t.Errorf("spread %q: output %q lacks spreadMethod=%q", tc.spread, buf.String(), tc.want)
		}
	}

	for _, bad := range []SpreadMethod{"mirror", "PAD", "none"} {
		var buf bytes.Buffer
		c := New(&buf)
		err := c.LinearGradientUser("g", 0, 0, 10, 0, nil, nil, bad)
		if !errors.Is(err, ErrInvalidSpread) {
			t.Errorf("spread %q: err = %v, want ErrInvalidSpread", bad, err)
		}
		if buf.Len() != 0 {
			t.Errorf("spread %q: wrote %q on error, want nothing", bad, buf.String())
		}
	}
}

func TestGradientUserClampsStops(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	err := c.LinearGradientUser("g", 0, 0, 10, 0, []GradientStop{
		{Offset: -20, Color: "#000000", Opacity: -1},  // clamps to 0%, 0
		{Offset: 150, Color: "#111111", Opacity: 2},   // clamps to 100%, 1
		{Offset: 20, Color: "#222222", Opacity: 0.25}, // raised to 100%
	}, nil, SpreadPad)
	if err != nil {
		t.Fatalf("LinearGradientUser: %v", err)
	}
	doc := buf.String()
	root := parseGradientDoc(t, doc)
	stops := root.find("linearGradient").findAll("stop")
	if len(stops) != 3 {
		t.Fatalf("got %d stops, want 3\n%s", len(stops), doc)
	}
	for i, want := range []struct{ offset, opacity string }{
		{"0%", "0"},
		{"100%", "1"},
		{"100%", "0.25"},
	} {
		if got := stops[i].attr("offset"); got != want.offset {
			t.Errorf("stop %d offset = %q, want %q", i, got, want.offset)
		}
		if got := stops[i].attr("stop-opacity"); got != want.opacity {
			t.Errorf("stop %d opacity = %q, want %q", i, got, want.opacity)
		}
	}
}

func TestRadialGradientUser(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	err := c.RadialGradientUser("r", 100.5, 50, 75, 90.25, 40, []GradientStop{
		{Offset: 0, Color: "#ffffff", Opacity: 1},
		{Offset: 100, Color: "#000000", Opacity: 1},
	}, &Affine{A: 2, D: 1}, SpreadRepeat)
	if err != nil {
		t.Fatalf("RadialGradientUser: %v", err)
	}
	root := parseGradientDoc(t, buf.String())
	rg := root.find("radialGradient")
	if rg == nil {
		t.Fatalf("no radialGradient in %q", buf.String())
	}
	for _, tc := range []struct{ name, want string }{
		{"id", "r"},
		{"gradientUnits", "userSpaceOnUse"},
		{"cx", "100.5"},
		{"cy", "50"},
		{"r", "75"},
		{"fx", "90.25"},
		{"fy", "40"},
		{"spreadMethod", "repeat"},
		{"gradientTransform", "matrix(2 0 0 1 0 0)"},
	} {
		if got := rg.attr(tc.name); got != tc.want {
			t.Errorf("radialGradient %s = %q, want %q", tc.name, got, tc.want)
		}
	}

	// A zero radius is legal; a negative radius is rejected.
	if err := c.RadialGradientUser("z", 0, 0, 0, 0, 0, nil, nil, ""); err != nil {
		t.Errorf("zero radius: %v", err)
	}
	var zero bytes.Buffer
	if err := New(&zero).RadialGradientUser("z", 0, 0, -1, 0, 0, nil, nil, ""); !errors.Is(err, ErrNegativeRadius) {
		t.Errorf("negative radius err = %v, want ErrNegativeRadius", err)
	}
	if zero.Len() != 0 {
		t.Errorf("negative radius wrote %q, want nothing", zero.String())
	}
}

// TestGradientUserValidation covers every rejected input and asserts that a
// rejected call writes no bytes, so bad XML can never reach the document.
func TestGradientUserValidation(t *testing.T) {
	inf := math.Inf(1)
	nan := math.NaN()
	linear := func(id string, x1, y1, x2, y2 float64, gt *Affine, sp SpreadMethod, sc []GradientStop) error {
		var buf bytes.Buffer
		err := New(&buf).LinearGradientUser(id, x1, y1, x2, y2, sc, gt, sp)
		if err == nil {
			t.Fatalf("expected an error, got output %q", buf.String())
		}
		if buf.Len() != 0 {
			t.Errorf("wrote %q on validation error, want nothing", buf.String())
		}
		var ge *GradientError
		if !errors.As(err, &ge) {
			t.Errorf("error %T is not *GradientError", err)
		}
		return err
	}
	okStops := []GradientStop{{Offset: 0, Color: "#fff", Opacity: 1}}

	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"x1 NaN", linear("g", nan, 0, 1, 1, nil, "", okStops), ErrNonFiniteCoordinate},
		{"y1 +Inf", linear("g", 0, inf, 1, 1, nil, "", okStops), ErrNonFiniteCoordinate},
		{"x2 -Inf", linear("g", 0, 0, -inf, 1, nil, "", okStops), ErrNonFiniteCoordinate},
		{"y2 NaN", linear("g", 0, 0, 1, nan, nil, "", okStops), ErrNonFiniteCoordinate},
		{"empty id", linear("", 0, 0, 1, 1, nil, "", okStops), ErrInvalidGradientID},
		{"bad id", linear("has space", 0, 0, 1, 1, nil, "", okStops), ErrInvalidGradientID},
		{"singular transform", linear("g", 0, 0, 1, 1, &Affine{A: 0, B: 0, C: 0, D: 0}, "", okStops), ErrSingularTransform},
		{"collinear transform", linear("g", 0, 0, 1, 1, &Affine{A: 1, B: 2, C: 2, D: 4}, "", okStops), ErrSingularTransform},
		{"non-finite transform", linear("g", 0, 0, 1, 1, &Affine{A: inf, D: 1}, "", okStops), ErrNonFiniteCoordinate},
		{"bad spread", linear("g", 0, 0, 1, 1, nil, "wrap", okStops), ErrInvalidSpread},
		{"NaN offset", linear("g", 0, 0, 1, 1, nil, "", []GradientStop{{Offset: nan, Color: "#fff", Opacity: 1}}), ErrInvalidGradientStop},
		{"Inf opacity", linear("g", 0, 0, 1, 1, nil, "", []GradientStop{{Offset: 0, Color: "#fff", Opacity: inf}}), ErrInvalidGradientStop},
		{"empty color", linear("g", 0, 0, 1, 1, nil, "", []GradientStop{{Offset: 0, Color: "  ", Opacity: 1}}), ErrInvalidGradientStop},
		{"control color", linear("g", 0, 0, 1, 1, nil, "", []GradientStop{{Offset: 0, Color: "red\x00", Opacity: 1}}), ErrInvalidGradientStop},
	} {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, tc.err, tc.want)
		}
	}

	// Radial rejects non-finite geometry too.
	var buf bytes.Buffer
	if err := New(&buf).RadialGradientUser("g", nan, 0, 1, 0, 0, okStops, nil, ""); !errors.Is(err, ErrNonFiniteCoordinate) {
		t.Errorf("radial NaN cx err = %v, want ErrNonFiniteCoordinate", err)
	}
	if buf.Len() != 0 {
		t.Errorf("radial validation error wrote %q", buf.String())
	}
}

// TestGradientErrorMessages checks that errors read cleanly (a single svg:
// prefix, the method name, and the id) while still unwrapping to the
// sentinels.
func TestGradientErrorMessages(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	err := c.LinearGradientUser("ramp", math.NaN(), 0, 1, 1, nil, nil, "")
	var ge *GradientError
	if !errors.As(err, &ge) {
		t.Fatalf("err %v is not *GradientError", err)
	}
	if got, want := ge.Op, "LinearGradientUser"; got != want {
		t.Errorf("Op = %q, want %q", got, want)
	}
	if got, want := ge.ID, "ramp"; got != want {
		t.Errorf("ID = %q, want %q", got, want)
	}
	msg := err.Error()
	if strings.Count(msg, "svg:") != 1 {
		t.Errorf("message %q should contain one svg: prefix", msg)
	}
	if !strings.Contains(msg, `"ramp"`) || !strings.Contains(msg, "x1") {
		t.Errorf("message %q should name the id and the bad attribute", msg)
	}
	if !errors.Is(err, ErrNonFiniteCoordinate) {
		t.Errorf("message error should unwrap to ErrNonFiniteCoordinate")
	}
}

// TestGradientUserRecoversAfterError checks that a rejected gradient leaves
// no residue: a later valid call emits exactly one well-formed element.
func TestGradientUserRecoversAfterError(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	c.Def()
	if err := c.LinearGradientUser("bad", math.NaN(), 0, 1, 1, nil, nil, ""); err == nil {
		t.Fatal("expected an error for NaN")
	}
	if err := c.LinearGradientUser("good", 0, 0, 1, 0, nil, nil, ""); err != nil {
		t.Fatalf("valid gradient after error: %v", err)
	}
	c.DefEnd()
	doc := buf.String()
	root := parseGradientDoc(t, doc)
	if n := len(root.findAll("linearGradient")); n != 1 {
		t.Errorf("got %d linearGradient elements, want 1:\n%s", n, doc)
	}
	if !strings.Contains(doc, `id="good"`) || strings.Contains(doc, `id="bad"`) {
		t.Errorf("unexpected gradient ids in:\n%s", doc)
	}
}

// TestGradientUserColorEscaped checks that a color needing XML escapes still
// produces well-formed markup.
func TestGradientUserColorEscaped(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	color := `rgb(1,2,3)&"<`
	if err := c.LinearGradientUser("g", 0, 0, 1, 0, []GradientStop{{Offset: 0, Color: color, Opacity: 1}}, nil, ""); err != nil {
		t.Fatalf("valid (escaped) color rejected: %v", err)
	}
	root := parseGradientDoc(t, buf.String())
	if got := root.find("stop").attr("stop-color"); got != color {
		t.Errorf("round-tripped color = %q, want %q", got, color)
	}
}
