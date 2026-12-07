package arena

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Wire format from protocol/PROTOCOL.md, version 3.
const (
	ProtocolVersion = 3

	FlagReinforcement = 1 << 0
	FlagShield        = 1 << 1
	FlagProtected     = 1 << 2
	FlagSpeed         = 1 << 3
	FlagRapid         = 1 << 4
	FlagDamage        = 1 << 5
	FlagRicochet      = 1 << 6
	FlagOvershield    = 1 << 7

	FrameLinkUp = 1 << 0

	// CrustaceanBit is set on every Crustaceanz troop and bullet ID.
	CrustaceanBit = 1 << 31

	frameKind       = 1
	minimapKind     = 2
	maxFrameTroops  = 600
	maxFrameBullets = 1024
	maxFramePowerUp = 48
	maxMinimap      = 2048
	minimapCell     = 32
	fixedScale      = 8
	maxPosition     = 8191.875
)

var errTruncated = errors.New("message ends early")

// Troop is the troop record shared by viewer frames and the link tick. Adjective and Noun index the
// words in protocol/tags.json.
type Troop struct {
	ID        uint32  `json:"id"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Angle     float64 `json:"angle"`
	HP        uint8   `json:"hp"`
	Flags     uint8   `json:"flags"`
	Adjective uint8   `json:"adjective"`
	Noun      uint8   `json:"noun"`
	Class     uint8   `json:"class"`
}

type Bullet struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Angle   float64 `json:"angle"`
	Faction uint8   `json:"faction"`
}

type PowerUp struct {
	ID   uint8   `json:"id"`
	Kind uint8   `json:"kind"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Frame is what one viewer sees in one frame: the troops, bullets and power-ups in their view.
type Frame struct {
	Tick     uint32    `json:"tick"`
	Flags    uint8     `json:"flags"`
	Ace      uint32    `json:"ace"`
	Veteran  uint32    `json:"veteran"`
	Troops   []Troop   `json:"troops"`
	Bullets  []Bullet  `json:"bullets"`
	PowerUps []PowerUp `json:"powerUps"`
}

// Dot is one troop on the minimap: its cell of minimapCell units and its faction.
type Dot struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Faction uint8   `json:"faction"`
}

// AppendFrame appends f to buf, dropping troops, bullets, and power-ups over the caps.
func AppendFrame(buf []byte, f *Frame) []byte {
	troopCount := min(len(f.Troops), maxFrameTroops)
	bulletCount := min(len(f.Bullets), maxFrameBullets)
	powerUpCount := min(len(f.PowerUps), maxFramePowerUp)

	buf = append(buf, frameKind)
	buf = binary.LittleEndian.AppendUint32(buf, f.Tick)
	buf = append(buf, f.Flags)
	buf = binary.LittleEndian.AppendUint32(buf, f.Ace)
	buf = binary.LittleEndian.AppendUint32(buf, f.Veteran)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(troopCount))
	buf = binary.LittleEndian.AppendUint16(buf, uint16(bulletCount))
	buf = append(buf, uint8(powerUpCount))

	for i := range troopCount {
		buf = appendTroop(buf, &f.Troops[i])
	}
	for _, b := range f.Bullets[:bulletCount] {
		buf = appendAngle(appendPosition(appendPosition(buf, b.X), b.Y), b.Angle)
		buf = append(buf, b.Faction)
	}
	for _, p := range f.PowerUps[:powerUpCount] {
		buf = appendPosition(appendPosition(append(buf, p.ID, p.Kind), p.X), p.Y)
	}

	return buf
}

// AppendMinimap appends the minimap of dots to buf, dropping dots over the cap. Dot positions are
// world units; the encoder turns them into cells.
func AppendMinimap(buf []byte, dots []Dot) []byte {
	count := min(len(dots), maxMinimap)
	buf = append(buf, minimapKind)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(count))
	for _, d := range dots[:count] {
		buf = append(buf, cell(d.X), cell(d.Y), d.Faction)
	}

	return buf
}

func cell(v float64) uint8 {
	if math.IsNaN(v) {
		return 0
	}

	return uint8(min(math.Floor(max(v, 0)/minimapCell), math.MaxUint8))
}

func appendTroop(buf []byte, t *Troop) []byte {
	buf = binary.LittleEndian.AppendUint32(buf, t.ID)
	buf = appendAngle(appendPosition(appendPosition(buf, t.X), t.Y), t.Angle)

	return append(buf, t.HP, t.Flags, t.Adjective, t.Noun, t.Class)
}

func appendPosition(buf []byte, v float64) []byte {
	if math.IsNaN(v) {
		v = 0
	}

	return binary.LittleEndian.AppendUint16(buf, uint16(math.Round(min(max(v, 0), maxPosition)*fixedScale)))
}

func appendAngle(buf []byte, angle float64) []byte {
	scaled := angle * 32768 / math.Pi
	if math.IsNaN(scaled) || math.Abs(scaled) >= 1<<62 {
		scaled = 0
	}

	return binary.LittleEndian.AppendUint16(buf, uint16(int64(math.Round(scaled)))) //nolint:gosec // G115: the angle encoding wraps into 16 bits.
}

func angleFrom(units uint16) float64 {
	return float64(int16(units)) * math.Pi / 32768 //nolint:gosec // G115: the wire angle is a signed 16-bit value.
}

// reader walks a binary message and remembers the first error.
type reader struct {
	data []byte
	err  error
}

func (r *reader) take(n int) []byte {
	if r.err != nil || len(r.data) < n {
		r.fail(errTruncated)
		return make([]byte, n)
	}
	b := r.data[:n]
	r.data = r.data[n:]

	return b
}

func (r *reader) u8() uint8   { return r.take(1)[0] }
func (r *reader) u16() uint16 { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *reader) u32() uint32 { return binary.LittleEndian.Uint32(r.take(4)) }

func (r *reader) position() float64 { return float64(r.u16()) / fixedScale }
func (r *reader) angle() float64    { return angleFrom(r.u16()) }

func (r *reader) troop() Troop {
	return Troop{
		ID: r.u32(), X: r.position(), Y: r.position(), Angle: r.angle(),
		HP: r.u8(), Flags: r.u8(), Adjective: r.u8(), Noun: r.u8(), Class: r.u8(),
	}
}

func (r *reader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *reader) finish() error {
	if r.err == nil && len(r.data) > 0 {
		return fmt.Errorf("%d trailing bytes", len(r.data))
	}

	return r.err
}
