// Canvas-coordinate gradients, floating point version.
//
// The original LinearGradient and RadialGradient methods express their
// geometry as percentages of the object bounding box
// (gradientUnits="objectBoundingBox"). The *User methods defined here write
// gradientUnits="userSpaceOnUse" with floating point canvas coordinates, an
// optional affine gradientTransform and a Pad, Repeat or Reflect
// spreadMethod, so a gradient shared by shapes of different sizes paints the
// same canvas-space gradient for all of them.
//
// All input is validated before a single byte is written. Validation failures
// are reported through GradientError, which unwraps to one of the Err...
// sentinels below, so callers can classify failures with errors.Is.

package svg

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SpreadMethod selects how a gradient is extended outside the range of its
// stops, matching the SVG spreadMethod attribute.
type SpreadMethod string

const (
	// SpreadPad extends the first and last stop colors beyond the ends of
	// the gradient (the SVG default). An empty SpreadMethod means SpreadPad.
	SpreadPad SpreadMethod = "pad"
	// SpreadRepeat repeats the gradient from the beginning beyond each end.
	SpreadRepeat SpreadMethod = "repeat"
	// SpreadReflect reflects the gradient at each end.
	SpreadReflect SpreadMethod = "reflect"
)

// Affine is a two-dimensional affine transformation matrix for the
// gradientTransform attribute:
//
//	| A C E |
//	| B D F |
//	| 0 0 1 |
//
// A point (x, y) maps to (A*x+C*y+E, B*x+D*y+F). A nil *Affine omits the
// gradientTransform attribute.
type Affine struct {
	A, B, C, D, E, F float64
}

// String returns the SVG matrix() representation of a.
func (a Affine) String() string {
	return fmt.Sprintf("matrix(%g %g %g %g %g %g)", a.A, a.B, a.C, a.D, a.E, a.F)
}

// GradientStop is a color stop for the canvas-coordinate gradients.
//
// Offset is a percentage in the range 0 to 100, matching Offcolor; values
// outside the range are clamped and an offset smaller than its predecessor
// is raised to that offset, as SVG requires. Opacity is clamped to 0..1.
// Non-finite offsets or opacities, and empty or non-XML colors, are rejected.
type GradientStop struct {
	Offset  float64
	Color   string
	Opacity float64
}

var (
	// ErrNonFiniteCoordinate is returned when a coordinate, a gradient
	// transform coefficient, or a stop value is NaN or infinite.
	ErrNonFiniteCoordinate = errors.New("svg: non-finite gradient value")
	// ErrSingularTransform is returned when the gradientTransform matrix
	// cannot be inverted (its determinant is zero or not finite).
	ErrSingularTransform = errors.New("svg: singular gradient transform")
	// ErrInvalidSpread is returned for a spread method other than pad,
	// repeat or reflect.
	ErrInvalidSpread = errors.New("svg: invalid spread method")
	// ErrInvalidGradientID is returned when the gradient id is empty or is
	// not an XML name, which would make the url(#id) reference ambiguous.
	ErrInvalidGradientID = errors.New("svg: invalid gradient id")
	// ErrInvalidGradientStop is returned for a non-finite stop offset or
	// opacity, or for an empty or non-XML color.
	ErrInvalidGradientStop = errors.New("svg: invalid gradient stop")
	// ErrNegativeRadius is returned when a radial gradient radius is
	// negative.
	ErrNegativeRadius = errors.New("svg: negative gradient radius")
)

// GradientError describes a rejected canvas-coordinate gradient. It unwraps
// to one of the Err... sentinels above, so errors.Is can classify it.
type GradientError struct {
	Op  string // method that failed, for example "LinearGradientUser"
	ID  string // gradient id, if one was supplied
	Msg string // human readable detail; defaults to Err's message
	Err error  // the sentinel (or a positioned wrapper of it)
}

// Error describes the rejected gradient.
func (e *GradientError) Error() string {
	detail := e.Msg
	if detail == "" && e.Err != nil {
		detail = e.Err.Error()
	}
	// The sentinel errors carry the package prefix themselves; drop one copy
	// so the method name and id appear in front of the reason once.
	detail = strings.TrimPrefix(detail, "svg: ")
	if e.ID != "" {
		return fmt.Sprintf("svg: %s %q: %s", e.Op, e.ID, detail)
	}
	return fmt.Sprintf("svg: %s: %s", e.Op, detail)
}

// Unwrap returns the underlying error for errors.Is and errors.As.
func (e *GradientError) Unwrap() error { return e.Err }

// LinearGradientUser constructs a linear color gradient identified by id
// along the canvas-space vector (x1,y1)-(x2,y2), using the stop colors in sc.
//
// The gradient is written with gradientUnits="userSpaceOnUse", so its
// coordinates refer to the user coordinate system of the referencing element
// rather than to its bounding box; shapes of different sizes share one canvas
// gradient. gt is an optional affine transform (nil omits gradientTransform)
// and spread selects the behavior outside the stop range ("" is SpreadPad).
//
// The method validates everything before writing anything. A nil return means
// the element was written; otherwise the method returns a *GradientError and
// writes nothing.
func (svg *SVG) LinearGradientUser(id string, x1, y1, x2, y2 float64, sc []GradientStop, gt *Affine, spread SpreadMethod) error {
	const op = "LinearGradientUser"
	if err := checkGradientID(op, id); err != nil {
		return err
	}
	for _, c := range []struct {
		name string
		v    float64
	}{{"x1", x1}, {"y1", y1}, {"x2", x2}, {"y2", y2}} {
		if !finiteGradient(c.v) {
			return newGradientError(op, id, fmt.Errorf("%w: %s", ErrNonFiniteCoordinate, c.name))
		}
	}
	sm, err := normalizeSpread(spread)
	if err != nil {
		return newGradientError(op, id, err)
	}
	if err := checkAffine(gt); err != nil {
		return newGradientError(op, id, err)
	}
	stops, err := normalizeStops(sc)
	if err != nil {
		return newGradientError(op, id, err)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<linearGradient id="%s" gradientUnits="userSpaceOnUse" x1="%s" y1="%s" x2="%s" y2="%s" spreadMethod="%s"`,
		id, svg.gradientNumber(x1), svg.gradientNumber(y1), svg.gradientNumber(x2), svg.gradientNumber(y2), string(sm))
	svg.writeGradientTransform(&b, gt)
	b.WriteString(">\n")
	svg.writeGradientStops(&b, stops)
	b.WriteString("</linearGradient>\n")
	return svg.writeGradient(b.String())
}

// RadialGradientUser constructs a radial color gradient identified by id in
// canvas coordinates: centered at (cx,cy) with radius r, with (fx,fy) the
// focal point of the light source. It is written with
// gradientUnits="userSpaceOnUse". r must be non-negative; zero paints the
// last stop color.
//
// gt and spread behave as in LinearGradientUser, and validation is likewise
// complete before anything is written.
func (svg *SVG) RadialGradientUser(id string, cx, cy, r, fx, fy float64, sc []GradientStop, gt *Affine, spread SpreadMethod) error {
	const op = "RadialGradientUser"
	if err := checkGradientID(op, id); err != nil {
		return err
	}
	for _, c := range []struct {
		name string
		v    float64
	}{{"cx", cx}, {"cy", cy}, {"r", r}, {"fx", fx}, {"fy", fy}} {
		if !finiteGradient(c.v) {
			return newGradientError(op, id, fmt.Errorf("%w: %s", ErrNonFiniteCoordinate, c.name))
		}
	}
	if r < 0 {
		return newGradientError(op, id, fmt.Errorf("%w: r=%s", ErrNegativeRadius, svg.gradientNumber(r)))
	}
	sm, err := normalizeSpread(spread)
	if err != nil {
		return newGradientError(op, id, err)
	}
	if err := checkAffine(gt); err != nil {
		return newGradientError(op, id, err)
	}
	stops, err := normalizeStops(sc)
	if err != nil {
		return newGradientError(op, id, err)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<radialGradient id="%s" gradientUnits="userSpaceOnUse" cx="%s" cy="%s" r="%s" fx="%s" fy="%s" spreadMethod="%s"`,
		id, svg.gradientNumber(cx), svg.gradientNumber(cy), svg.gradientNumber(r),
		svg.gradientNumber(fx), svg.gradientNumber(fy), string(sm))
	svg.writeGradientTransform(&b, gt)
	b.WriteString(">\n")
	svg.writeGradientStops(&b, stops)
	b.WriteString("</radialGradient>\n")
	return svg.writeGradient(b.String())
}

type normalizedStop struct {
	offset  float64
	color   string
	opacity float64
}

func newGradientError(op, id string, err error) error {
	return &GradientError{Op: op, ID: id, Err: err}
}

func checkGradientID(op, id string) error {
	if !validGradientID(id) {
		return newGradientError(op, id, fmt.Errorf("%w: %q", ErrInvalidGradientID, id))
	}
	return nil
}

func validGradientID(id string) bool {
	if id == "" {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if i == 0 {
			if !isNameStart(c) {
				return false
			}
			continue
		}
		if !isNameChar(c) {
			return false
		}
	}
	return true
}

func isNameStart(c byte) bool {
	return c == '_' || c == ':' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func isNameChar(c byte) bool {
	return isNameStart(c) || c == '-' || c == '.' || (c >= '0' && c <= '9')
}

func normalizeSpread(s SpreadMethod) (SpreadMethod, error) {
	switch s {
	case "", SpreadPad:
		return SpreadPad, nil
	case SpreadRepeat, SpreadReflect:
		return s, nil
	}
	return "", fmt.Errorf("%w: %q", ErrInvalidSpread, string(s))
}

func checkAffine(a *Affine) error {
	if a == nil {
		return nil
	}
	for _, v := range []float64{a.A, a.B, a.C, a.D, a.E, a.F} {
		if !finiteGradient(v) {
			return fmt.Errorf("%w: gradientTransform", ErrNonFiniteCoordinate)
		}
	}
	det := a.A*a.D - a.B*a.C
	if det == 0 || !finiteGradient(det) {
		return fmt.Errorf("%w: determinant %g", ErrSingularTransform, det)
	}
	return nil
}

func normalizeStops(sc []GradientStop) ([]normalizedStop, error) {
	out := make([]normalizedStop, 0, len(sc))
	prev := 0.0
	for i, s := range sc {
		if !finiteGradient(s.Offset) {
			return nil, fmt.Errorf("%w: stop %d: non-finite offset", ErrInvalidGradientStop, i)
		}
		if !finiteGradient(s.Opacity) {
			return nil, fmt.Errorf("%w: stop %d: non-finite opacity", ErrInvalidGradientStop, i)
		}
		if !validGradientColor(s.Color) {
			return nil, fmt.Errorf("%w: stop %d: invalid color", ErrInvalidGradientStop, i)
		}
		offset := s.Offset
		if offset < 0 {
			offset = 0
		}
		if offset > 100 {
			offset = 100
		}
		if offset < prev {
			offset = prev
		}
		prev = offset
		opacity := s.Opacity
		if opacity < 0 {
			opacity = 0
		}
		if opacity > 1 {
			opacity = 1
		}
		out = append(out, normalizedStop{offset: offset, color: s.Color, opacity: opacity})
	}
	return out, nil
}

func validGradientColor(color string) bool {
	if strings.TrimSpace(color) == "" || !utf8.ValidString(color) {
		return false
	}
	for _, r := range color {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func finiteGradient(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// gradientNumber formats an attribute value using the SVG's configured
// decimal precision.
func (svg *SVG) gradientNumber(v float64) string {
	if v == 0 {
		v = 0
	}
	return strconv.FormatFloat(v, 'f', svg.Decimals, 64)
}

var gradientAttrEscaper = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	`"`, "&quot;",
	"'", "&apos;",
)

func (svg *SVG) writeGradientTransform(b *strings.Builder, gt *Affine) {
	if gt != nil {
		fmt.Fprintf(b, ` gradientTransform="%s"`, gt.String())
	}
}

func (svg *SVG) writeGradientStops(b *strings.Builder, stops []normalizedStop) {
	for _, s := range stops {
		fmt.Fprintf(b, `<stop offset="%s%%" stop-color="%s" stop-opacity="%s"/>`+"\n",
			svg.gradientNumber(s.offset), gradientAttrEscaper.Replace(s.color), svg.gradientNumber(s.opacity))
	}
}

func (svg *SVG) writeGradient(doc string) error {
	_, err := fmt.Fprint(svg.Writer, doc)
	return err
}
