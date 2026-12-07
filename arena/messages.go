package arena

// Text messages from protocol/PROTOCOL.md. Type holds the message's "type" field.

// Faction is a faction's name on the wire.
type Faction string

const (
	FactionGopherz     Faction = "gopherz"
	FactionCrustaceanz Faction = "crustaceanz"
)

// Join is the first message a client sends.
type Join struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// Ping and Pong time the client's round trip. Ping is sent by the client, and Pong answers it right
// after the next frame, so the round trip includes the wait for the step.
type Ping struct {
	Type string `json:"type"`
}

var pongMessage = []byte(`{"type":"pong"}`)

type Welcome struct {
	Type     string  `json:"type"`
	Protocol int     `json:"protocol"`
	ID       uint32  `json:"id"`
	Faction  Faction `json:"faction"`
	Name     string  `json:"name"`
}

type Death struct {
	Type          string  `json:"type"`
	Killer        string  `json:"killer"`
	KillerFaction Faction `json:"killerFaction"`
}

type FactionScore struct {
	Score   uint32 `json:"score"`
	Players int    `json:"players"`
	Humans  int    `json:"humans"`
}

type Leader struct {
	Name    string  `json:"name"`
	Faction Faction `json:"faction"`
	Score   uint32  `json:"score"`
	Bot     bool    `json:"bot"`
}

type Scores struct {
	Type     string                   `json:"type"`
	Factions map[Faction]FactionScore `json:"factions"`
	Top      []Leader                 `json:"top"`
}

// Meter is one server's live numbers. Tasks counts goroutines here and Tokio tasks on Crustaceanz.
type Meter struct {
	Runtime        string  `json:"runtime"`
	RSSBytes       uint64  `json:"rssBytes"`
	CPUPercent     float64 `json:"cpuPercent"`
	StepMicros     float64 `json:"stepMicros"`
	Tasks          int     `json:"tasks"`
	BytesPerSecond uint64  `json:"bytesPerSecond"`
	Players        int     `json:"players"`
}

// MeterMessage tells clients both meters. The peer's meter and the RTT are left out while the link is down.
type MeterMessage struct {
	Type          string   `json:"type"`
	Gopherz       *Meter   `json:"gopherz,omitempty"`
	Crustaceanz   *Meter   `json:"crustaceanz,omitempty"`
	LinkRTTMillis *float64 `json:"linkRttMillis,omitempty"`
}

// Hello opens the link in both directions.
type Hello struct {
	Type     string  `json:"type"`
	Protocol int     `json:"protocol"`
	Faction  Faction `json:"faction"`
}

type LinkScore struct {
	ID    uint32 `json:"id"`
	Name  string `json:"name"`
	Score uint32 `json:"score"`
	Bot   bool   `json:"bot"`
}

type LinkScores struct {
	Type    string      `json:"type"`
	Players []LinkScore `json:"players"`
}

type LinkMeter struct {
	Type  string `json:"type"`
	Meter Meter  `json:"meter"`
}

// ref returns m, or nil for a missing meter, which JSON then leaves out.
func (m Meter) ref() *Meter {
	if m.Runtime == "" {
		return nil
	}

	return &m
}

// Stats is the shared arena at a glance, served by GET /stats. The peer's meter and the RTT are left
// out while the link is down.
type Stats struct {
	LinkUp        bool                     `json:"linkUp"`
	LinkRTTMillis *float64                 `json:"linkRttMillis,omitempty"`
	Factions      map[Faction]FactionScore `json:"factions"`
	Meters        map[Faction]Meter        `json:"meters"`
}
