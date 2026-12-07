package arena

import (
	"encoding/binary"
	"fmt"
)

const (
	linkTickKind      = 16
	maxLinkTroops     = 1024
	maxLinkTickEvents = 4096
)

// EventType names a link event. The values are the wire bytes.
type EventType uint8

const (
	EventBullet EventType = iota + 1
	EventSpecial
	EventClaim
	EventPickup
	EventSpawn
	EventHit
	EventKill
)

// Event is one link event. Only the fields its type carries are set; see protocol/PROTOCOL.md.
type Event struct {
	Type      EventType
	BulletID  uint32
	ShooterID uint32
	VictimID  uint32
	TroopID   uint32
	PowerUpID uint8
	X, Y      float64
	Angle     float64
	// Class and Flags are the shooter's when a bullet is fired.
	Class uint8
	Flags uint8
}

// LinkTick is what one server tells the other each tick: its own faction's troops and events.
type LinkTick struct {
	Tick   uint32
	Troops []Troop
	Events []Event
}

// AppendLinkTick appends t to buf, skipping events of unknown type and dropping anything over the caps.
func AppendLinkTick(buf []byte, t *LinkTick) []byte {
	troopCount := min(len(t.Troops), maxLinkTroops)

	buf = append(buf, linkTickKind)
	buf = binary.LittleEndian.AppendUint32(buf, t.Tick)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(troopCount))
	for i := range troopCount {
		buf = appendTroop(buf, &t.Troops[i])
	}
	countAt := len(buf)
	buf = append(buf, 0, 0)
	var eventCount uint16
	for i := range t.Events {
		if eventCount == maxLinkTickEvents {
			break
		}
		if t.Events[i].Type < EventBullet || t.Events[i].Type > EventKill {
			continue
		}
		buf = appendEvent(buf, &t.Events[i])
		eventCount++
	}
	binary.LittleEndian.PutUint16(buf[countAt:], eventCount)

	return buf
}

// DecodeLinkTick reads a link tick, rejecting anything over the caps or malformed.
func DecodeLinkTick(data []byte) (LinkTick, error) {
	r := reader{data: data}
	if kind := r.u8(); kind != linkTickKind {
		return LinkTick{}, fmt.Errorf("link kind %d, want %d", kind, linkTickKind)
	}

	t := LinkTick{Tick: r.u32()}
	troopCount := int(r.u16())
	if troopCount > maxLinkTroops {
		return LinkTick{}, fmt.Errorf("tick has %d troops, over %d", troopCount, maxLinkTroops)
	}
	for range troopCount {
		if r.err != nil {
			break
		}
		t.Troops = append(t.Troops, r.troop())
	}

	eventCount := int(r.u16())
	if eventCount > maxLinkTickEvents {
		return LinkTick{}, fmt.Errorf("tick has %d events, over %d", eventCount, maxLinkTickEvents)
	}
	for range eventCount {
		if r.err != nil {
			break
		}
		t.Events = append(t.Events, r.event())
	}

	if err := r.finish(); err != nil {
		return LinkTick{}, err
	}

	return t, nil
}

func appendEvent(buf []byte, e *Event) []byte {
	buf = append(buf, uint8(e.Type))
	switch e.Type {
	case EventBullet:
		buf = binary.LittleEndian.AppendUint32(buf, e.BulletID)
		buf = binary.LittleEndian.AppendUint32(buf, e.ShooterID)
		buf = appendAngle(appendPosition(appendPosition(buf, e.X), e.Y), e.Angle)
		buf = append(buf, e.Class, e.Flags)
	case EventSpecial:
		buf = binary.LittleEndian.AppendUint32(buf, e.TroopID)
	case EventClaim, EventPickup:
		buf = binary.LittleEndian.AppendUint32(append(buf, e.PowerUpID), e.TroopID)
	case EventSpawn:
		buf = append(buf, e.PowerUpID)
	case EventHit, EventKill:
		buf = binary.LittleEndian.AppendUint32(buf, e.BulletID)
		buf = binary.LittleEndian.AppendUint32(buf, e.ShooterID)
		buf = binary.LittleEndian.AppendUint32(buf, e.VictimID)
	}

	return buf
}

func (r *reader) event() Event {
	e := Event{Type: EventType(r.u8())}
	switch e.Type {
	case EventBullet:
		e.BulletID, e.ShooterID = r.u32(), r.u32()
		e.X, e.Y, e.Angle = r.position(), r.position(), r.angle()
		e.Class, e.Flags = r.u8(), r.u8()
	case EventSpecial:
		e.TroopID = r.u32()
	case EventClaim, EventPickup:
		e.PowerUpID, e.TroopID = r.u8(), r.u32()
	case EventSpawn:
		e.PowerUpID = r.u8()
	case EventHit, EventKill:
		e.BulletID, e.ShooterID, e.VictimID = r.u32(), r.u32(), r.u32()
	default:
		r.fail(fmt.Errorf("unknown event type %d", e.Type))
	}

	return e
}
