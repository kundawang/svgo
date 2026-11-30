// Canvas-coordinate gradients.
//
// The original LinearGradient and RadialGradient methods express their
// geometry as percentages of the object bounding box
// (gradientUnits="objectBoundingBox"): the same gradient stretches to fit
// each shape that references it, and a skewed gradient requires hand-written
// XML.
//
// The *User methods defined here emit gradientUnits="userSpaceOnUse" with
// floating point canvas coordinates, an optional affine gradientTransform and
// a Pad, Repeat or Reflect spreadMethod. Because the geometry is resolved in
// the canvas coordinate system, every shape that references the gradient --
// whatever its size -- paints the same canvas-space gradient, and gradients
// can be skewed or scaled with a matrix.
//
// All input is validated before a single byte is written. Validation failures
// are reported through GradientError, which unwraps to one of the Err...
// sentinels below, so callers can classify failures with errors.Is. A failed
// call writes nothing; a gradient element is either written whole or not at
// all.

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
	return fmt.Sprintf("matrix(%s %s %s %s %s %s)",
		gradientNumber(a.A), gradientNumber(a.B), gradientNumber(a.C),
		gradientNumber(a.D), gradientNumber(a.E), gradientNumber(a.F))
}

// GradientStop is a color stop for the canvas-coordinate gradients.
//
// Offset is a percentage in the range 0 to 100, matching Offcolor. Values
// outside the range are clamped, and a value smaller than the preceding
// stop's offset is raised to that offset, as required by SVG. Opacity is in
// the range 0 (transparent) to 1 (opaque) and is clamped the same way.
//
// Non-finite offsets or opacities, an empty color and colors that cannot be
// written into XML are rejected.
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
// The gradient is written with gradientUnits="userSpaceOnUse", so the
// coordinates refer to the user coordinate system of the element that
// references the gradient, not to the bounding box of that element. A
// gradient shared by shapes of different sizes therefore paints identically
// at a given canvas position.
//
// gt is an optional affine transform applied to the gradient (nil omits
// gradientTransform). spread selects the behavior outside the stop range;
// the empty SpreadMethod is treated as SpreadPad.
//
// Validation happens before writing. If id is not an XML name, a coordinate
// or transform coefficient is non-finite, the transform is singular, spread
// is not a known method, or a stop is invalid, the method returns a
// *GradientError and writes nothing. A returned nil means the element was
// written successfully.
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
		id, gradientNumber(x1), gradientNumber(y1), gradientNumber(x2), gradientNumber(y2), string(sm))
	writeGradientTransform(&b, gt)
	b.WriteString(">\n")
	writeGradientStops(&b, stops)
	b.WriteString("</linearGradient>\n")
	return svg.writeGradient(b.String())
}

// RadialGradientUser constructs a radial color gradient identified by id in
// canvas coordinates.
//
// The gradient is centered at (cx,cy) with radius r; (fx,fy) is the focal
// point of the light source. It is written with
// gradientUnits="userSpaceOnUse", so the coordinates refer to the user
// coordinate system rather than to the bounding box of each referencing
// element.
//
// gt and spread behave as in LinearGradientUser. r must be non-negative
// (zero is allowed and paints the last stop color). As with
// LinearGradientUser, all values are validated before anything is written;
// on failure a *GradientError is returned and nothing is written.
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
		return newGradientError(op, id, fmt.Errorf("%w: r=%s", ErrNegativeRadius, gradientNumber(r)))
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
		id, gradientNumber(cx), gradientNumber(cy), gradientNumber(r),
		gradientNumber(fx), gradientNumber(fy), string(sm))
	writeGradientTransform(&b, gt)
	b.WriteString(">\n")
	writeGradientStops(&b, stops)
	b.WriteString("</radialGradient>\n")
	return svg.writeGradient(b.String())
}

// normalizedStop is a validated GradientStop ready to be written.
type normalizedStop struct {
	offset  float64 // percentage, 0..100
	color   string
	opacity float64 // 0..1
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

// validGradientID reports whether id is a non-empty ASCII XML name. Keeping
// the id to XML name characters makes url(#id) references unambiguous and
// means the id can be written without escaping.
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

// normalizeSpread maps the zero value to SpreadPad and rejects anything that
// is not one of the three SVG spread methods.
func normalizeSpread(s SpreadMethod) (SpreadMethod, error) {
	switch s {
	case "", SpreadPad:
		return SpreadPad, nil
	case SpreadRepeat, SpreadReflect:
		return s, nil
	}
	return "", fmt.Errorf("%w: %q", ErrInvalidSpread, string(s))
}

// checkAffine rejects non-finite coefficients and matrices that cannot be
// inverted. A determinant that overflows to infinity counts as singular: no
// renderer can invert it.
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
		return fmt.Errorf("%w: determinant %s", ErrSingularTransform, gradientNumber(det))
	}
	return nil
}

// normalizeStops validates and clamps the stop sequence. SVG clamps offsets
// to [0,100] and raises an out-of-order offset to its predecessor; the same
// rules apply here. Opacity is clamped to [0,1]. Non-finite values are
// errors rather than silently corrupting the output.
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

// validGradientColor reports whether color can be written into an XML
// attribute. The color syntax itself is left to the SVG user agent; this
// check guarantees well-formed output by rejecting empty values, invalid
// UTF-8 and XML control characters.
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

// gradientNumber formats a floating point attribute value without an
// exponent. Negative zero is normalized so the output does not depend on how
// zero was produced.
func gradientNumber(v float64) string {
	if v == 0 {
		v = 0
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

var gradientAttrEscaper = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	`"`, "&quot;",
	"'", "&apos;",
)

func writeGradientTransform(b *strings.Builder, gt *Affine) {
	if gt != nil {
		fmt.Fprintf(b, ` gradientTransform="%s"`, gt.String())
	}
}

func writeGradientStops(b *strings.Builder, stops []normalizedStop) {
	for _, s := range stops {
		fmt.Fprintf(b, `<stop offset="%s%%" stop-color="%s" stop-opacity="%s"/>`+"\n",
			gradientNumber(s.offset), gradientAttrEscaper.Replace(s.color), gradientNumber(s.opacity))
	}
}

// writeGradient writes a fully built element in a single call, so a
// validation failure can never leave a partial element behind.
func (svg *SVG) writeGradient(doc string) error {
	_, err := fmt.Fprint(svg.Writer, doc)
	return err
}
