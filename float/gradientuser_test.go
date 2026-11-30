package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"math"
	"strings"
	"testing"
)

type fgnode struct {
	XMLName  xml.Name
	Attr     []xml.Attr `xml:",any,attr"`
	Children []fgnode   `xml:",any"`
}

func (n *fgnode) attr(name string) string {
	for _, a := range n.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n *fgnode) find(tag string) *fgnode {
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

func (n *fgnode) findAll(tag string) []*fgnode {
	var out []*fgnode
	if n.XMLName.Local == tag {
		out = append(out, n)
	}
	for i := range n.Children {
		out = append(out, n.Children[i].findAll(tag)...)
	}
	return out
}

func parseFloatGradient(t *testing.T, doc string) *fgnode {
	t.Helper()
	var root fgnode
	if err := xml.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatalf("output is not well-formed XML: %v\n%s", err, doc)
	}
	return &root
}

// TestFloatGradientLegacyBytesUnchanged locks the percentage entry points.
func TestFloatGradientLegacyBytesUnchanged(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	c.LinearGradient("lg", 0, 100, 0, 0, []Offcolor{
		{Offset: 0, Color: "#ff0000", Opacity: 1},
		{Offset: 100, Color: "#0000ff", Opacity: 0.5},
	})
	want := `<linearGradient id="lg" x1="0%" y1="100%" x2="0%" y2="0%">` + "\n" +
		`<stop offset="0%" stop-color="#ff0000" stop-opacity="1.00"/>` + "\n" +
		`<stop offset="100%" stop-color="#0000ff" stop-opacity="0.50"/>` + "\n" +
		`</linearGradient>` + "\n"
	if got := buf.String(); got != want {
		t.Errorf("legacy gradient output changed:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestFloatGradientUserFixedDocument mirrors the two-rectangle fixture in the
// integer package, using fractional coordinates and the configured decimal
// precision.
func TestFloatGradientUserFixedDocument(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	c.Start(640, 360)
	c.Def()
	if err := c.LinearGradientUser("ramp", 0.5, 0, 639.5, 0, []GradientStop{
		{Offset: 0, Color: "#ff0000", Opacity: 1},
		{Offset: 100, Color: "#00ff00", Opacity: 1},
	}, nil, SpreadPad); err != nil {
		t.Fatalf("LinearGradientUser: %v", err)
	}
	c.DefEnd()
	c.Rect(0, 0, 300, 60, "fill:url(#ramp)")
	c.Rect(0, 80, 600, 60, "fill:url(#ramp)")
	c.End()

	root := parseFloatGradient(t, buf.String())
	lg := root.find("linearGradient")
	if lg == nil {
		t.Fatalf("no linearGradient:\n%s", buf.String())
	}
	for _, tc := range []struct{ name, want string }{
		{"id", "ramp"},
		{"gradientUnits", "userSpaceOnUse"},
		{"x1", "0.50"},
		{"x2", "639.50"},
		{"spreadMethod", "pad"},
	} {
		if got := lg.attr(tc.name); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, got, tc.want)
		}
	}
	if _, ok := lg.attrOK("gradientTransform"); ok {
		t.Error("gradientTransform should be omitted when gt is nil")
	}
	stops := lg.findAll("stop")
	if len(stops) != 2 {
		t.Fatalf("got %d stops, want 2", len(stops))
	}
	// The two rects have different widths but share the same user-space
	// gradient; both reference the same id.
	rects := root.findAll("rect")
	if len(rects) != 2 {
		t.Fatalf("got %d rects, want 2", len(rects))
	}
	for _, r := range rects {
		if got := r.attr("style"); got != "fill:url(#ramp)" {
			t.Errorf("rect style = %q, want fill:url(#ramp)", got)
		}
	}
}

func (n *fgnode) attrOK(name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

func TestFloatGradientUserTransformAndSpread(t *testing.T) {
	var buf bytes.Buffer
	c := New(&buf)
	c.Decimals = 3
	err := c.RadialGradientUser("r", 100.25, 50.125, 75.5, 90.75, 40.5, []GradientStop{
		{Offset: 12.5, Color: "#ffffff", Opacity: 0.125},
	}, &Affine{A: 2, D: 1.5, E: 10}, SpreadReflect)
	if err != nil {
		t.Fatalf("RadialGradientUser: %v", err)
	}
	root := parseFloatGradient(t, buf.String())
	rg := root.find("radialGradient")
	for _, tc := range []struct{ name, want string }{
		{"gradientUnits", "userSpaceOnUse"},
		{"cx", "100.250"},
		{"cy", "50.125"},
		{"r", "75.500"},
		{"fx", "90.750"},
		{"fy", "40.500"},
		{"spreadMethod", "reflect"},
		{"gradientTransform", "matrix(2 0 0 1.5 10 0)"},
	} {
		if got := rg.attr(tc.name); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, got, tc.want)
		}
	}
	stop := rg.find("stop")
	if got, want := stop.attr("offset"), "12.500%"; got != want {
		t.Errorf("offset = %q, want %q", got, want)
	}
	if got, want := stop.attr("stop-opacity"), "0.125"; got != want {
		t.Errorf("opacity = %q, want %q", got, want)
	}
}

func TestFloatGradientUserDefaults(t *testing.T) {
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
		if err := New(&buf).LinearGradientUser("g", 0, 0, 1, 0, nil, nil, tc.spread); err != nil {
			t.Fatalf("spread %q: %v", tc.spread, err)
		}
		if !strings.Contains(buf.String(), `spreadMethod="`+tc.want+`"`) {
			t.Errorf("spread %q: output %q lacks %q", tc.spread, buf.String(), tc.want)
		}
	}
}

// TestFloatGradientUserValidation checks every rejected input, that nothing
// is written on failure, and that the error classifies.
func TestFloatGradientUserValidation(t *testing.T) {
	inf := math.Inf(1)
	nan := math.NaN()
	ok := []GradientStop{{Offset: 0, Color: "#fff", Opacity: 1}}

	linear := func(id string, x1, y1, x2, y2 float64, gt *Affine, sp SpreadMethod, sc []GradientStop) error {
		var buf bytes.Buffer
		err := New(&buf).LinearGradientUser(id, x1, y1, x2, y2, sc, gt, sp)
		if err == nil {
			t.Fatalf("expected an error, got %q", buf.String())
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

	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"x1 NaN", linear("g", nan, 0, 1, 1, nil, "", ok), ErrNonFiniteCoordinate},
		{"y2 Inf", linear("g", 0, 0, 1, inf, nil, "", ok), ErrNonFiniteCoordinate},
		{"empty id", linear("", 0, 0, 1, 1, nil, "", ok), ErrInvalidGradientID},
		{"sing transform", linear("g", 0, 0, 1, 1, &Affine{A: 1, B: 2, C: 2, D: 4}, "", ok), ErrSingularTransform},
		{"inf transform", linear("g", 0, 0, 1, 1, &Affine{A: 1, E: inf, D: 1}, "", ok), ErrNonFiniteCoordinate},
		{"bad spread", linear("g", 0, 0, 1, 1, nil, "wrap", ok), ErrInvalidSpread},
		{"NaN opacity", linear("g", 0, 0, 1, 1, nil, "", []GradientStop{{Offset: 0, Color: "#fff", Opacity: nan}}), ErrInvalidGradientStop},
		{"bad color", linear("g", 0, 0, 1, 1, nil, "", []GradientStop{{Offset: 0, Color: string([]byte{0xff}), Opacity: 1}}), ErrInvalidGradientStop},
	} {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, tc.err, tc.want)
		}
	}

	var buf bytes.Buffer
	if err := New(&buf).RadialGradientUser("g", 0, 0, -0.5, 0, 0, ok, nil, ""); !errors.Is(err, ErrNegativeRadius) {
		t.Errorf("negative radius err = %v, want ErrNegativeRadius", err)
	}
	if buf.Len() != 0 {
		t.Errorf("negative radius wrote %q", buf.String())
	}
}

func TestFloatGradientUserClamp(t *testing.T) {
	var buf bytes.Buffer
	err := New(&buf).LinearGradientUser("g", 0, 0, 10, 0, []GradientStop{
		{Offset: -5, Color: "#000", Opacity: -1},
		{Offset: 200, Color: "#111", Opacity: 2},
		{Offset: 50, Color: "#222", Opacity: 0.5},
	}, nil, "")
	if err != nil {
		t.Fatalf("LinearGradientUser: %v", err)
	}
	stops := parseFloatGradient(t, buf.String()).find("linearGradient").findAll("stop")
	for i, want := range []struct{ offset, opacity string }{
		{"0.00%", "0.00"},
		{"100.00%", "1.00"},
		{"100.00%", "0.50"},
	} {
		if got := stops[i].attr("offset"); got != want.offset {
			t.Errorf("stop %d offset = %q, want %q", i, got, want.offset)
		}
		if got := stops[i].attr("stop-opacity"); got != want.opacity {
			t.Errorf("stop %d opacity = %q, want %q", i, got, want.opacity)
		}
	}
}
