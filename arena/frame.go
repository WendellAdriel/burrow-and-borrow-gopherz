package arena

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

// Wire format from protocol/PROTOCOL.md, version 1.
const (
	ProtocolVersion = 1

	FlagHuman     = 1 << 0
	FlagShield    = 1 << 1
	FlagProtected = 1 << 2
	FlagSpeed     = 1 << 3
	FlagRapid     = 1 << 4

	ButtonFire    = 1 << 0
	ButtonSpecial = 1 << 1

	FrameLinkUp = 1 << 0

	// CrustaceanBit is set on every Crustaceanz player and bullet ID.
	CrustaceanBit = 1 << 31

	MaxNameBytes = 16

	frameKind       = 1
	inputKind       = 1
	inputSize       = 7
	maxFramePlayers = 96
	maxFrameBullets = 256
	maxFramePowerUp = 16
	fixedScale      = 16
	maxPosition     = 4095.9375
)

var errTruncated = errors.New("message ends early")

// Player is the player record shared by client frames and the link tick.
type Player struct {
	ID    uint32  `json:"id"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Angle float64 `json:"angle"`
	HP    uint8   `json:"hp"`
	Flags uint8   `json:"flags"`
	Name  string  `json:"name"`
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

// Frame is what one player sees in one tick. Players[0] is always the receiving player.
type Frame struct {
	Tick     uint32    `json:"tick"`
	Flags    uint8     `json:"flags"`
	Special  uint8     `json:"special"`
	Respawn  uint8     `json:"respawn"`
	Score    uint32    `json:"score"`
	Players  []Player  `json:"players"`
	Bullets  []Bullet  `json:"bullets"`
	PowerUps []PowerUp `json:"powerUps"`
}

// Input is a player's controls, sent by the client whenever they change.
type Input struct {
	Fire      bool    `json:"fire"`
	Special   bool    `json:"special"`
	MoveAngle float64 `json:"moveAngle"`
	MovePower uint8   `json:"movePower"`
	AimAngle  float64 `json:"aimAngle"`
}

// AppendFrame appends f to buf, dropping players, bullets, and power-ups over the caps.
func AppendFrame(buf []byte, f *Frame) []byte {
	playerCount := min(len(f.Players), maxFramePlayers)
	bulletCount := min(len(f.Bullets), maxFrameBullets)
	powerUpCount := min(len(f.PowerUps), maxFramePowerUp)

	buf = append(buf, frameKind)
	buf = binary.LittleEndian.AppendUint32(buf, f.Tick)
	buf = append(buf, f.Flags, f.Special, f.Respawn)
	buf = binary.LittleEndian.AppendUint32(buf, f.Score)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(playerCount))
	buf = binary.LittleEndian.AppendUint16(buf, uint16(bulletCount))
	buf = append(buf, uint8(powerUpCount))

	for i := range playerCount {
		buf = appendPlayer(buf, &f.Players[i])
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

// DecodeInput reads a client input message.
func DecodeInput(data []byte) (Input, error) {
	if len(data) != inputSize {
		return Input{}, fmt.Errorf("input of %d bytes, want %d", len(data), inputSize)
	}
	if data[0] != inputKind {
		return Input{}, fmt.Errorf("input kind %d, want %d", data[0], inputKind)
	}

	return Input{
		Fire:      data[1]&ButtonFire != 0,
		Special:   data[1]&ButtonSpecial != 0,
		MoveAngle: angleFrom(binary.LittleEndian.Uint16(data[2:])),
		MovePower: data[4],
		AimAngle:  angleFrom(binary.LittleEndian.Uint16(data[5:])),
	}, nil
}

func appendPlayer(buf []byte, p *Player) []byte {
	buf = binary.LittleEndian.AppendUint32(buf, p.ID)
	buf = appendAngle(appendPosition(appendPosition(buf, p.X), p.Y), p.Angle)
	buf = append(buf, p.HP, p.Flags)
	if p.Flags&FlagHuman == 0 {
		return buf
	}

	name := CutName(p.Name)

	return append(append(buf, uint8(min(len(name), MaxNameBytes))), name...)
}

// CutName shortens name to MaxNameBytes without splitting a character.
func CutName(name string) string {
	if len(name) <= MaxNameBytes {
		return name
	}
	end := MaxNameBytes
	for end > 0 && !utf8.RuneStart(name[end]) {
		end--
	}

	return name[:end]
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

func (r *reader) player() Player {
	p := Player{ID: r.u32(), X: r.position(), Y: r.position(), Angle: r.angle(), HP: r.u8(), Flags: r.u8()}
	if p.Flags&FlagHuman == 0 {
		return p
	}

	length := int(r.u8())
	if length > MaxNameBytes {
		r.fail(fmt.Errorf("name of %d bytes is over the %d byte limit", length, MaxNameBytes))
		return p
	}
	name := r.take(length)
	if !utf8.Valid(name) {
		r.fail(errors.New("name is not UTF-8"))
	}
	p.Name = string(name)

	return p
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
