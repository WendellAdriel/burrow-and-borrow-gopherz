package arena

// Text messages from protocol/PROTOCOL.md. Type holds the message's "type" field.

// Faction is a faction's name on the wire.
type Faction string

const (
	FactionGopherz     Faction = "gopherz"
	FactionCrustaceanz Faction = "crustaceanz"
)

// View is the part of the map a viewer sees, sent whenever their camera moves.
type View struct {
	Type string  `json:"type"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

// Welcome is the first message a viewer gets.
type Welcome struct {
	Type     string  `json:"type"`
	Protocol int     `json:"protocol"`
	Server   Faction `json:"server"`
	Arena    string  `json:"arena"`
}

// Meter is one server's live numbers. Tasks counts goroutines here and Tokio tasks on Crustaceanz.
type Meter struct {
	Runtime        string  `json:"runtime"`
	RSSBytes       uint64  `json:"rssBytes"`
	CPUPercent     float64 `json:"cpuPercent"`
	StepMicros     float64 `json:"stepMicros"`
	Tasks          int     `json:"tasks"`
	BytesPerSecond uint64  `json:"bytesPerSecond"`
	Troops         int     `json:"troops"`
	Viewers        int     `json:"viewers"`
}

// Totals are one faction's numbers in a battle.
type Totals struct {
	Alive                  int                   `json:"alive"`
	PeakAlive              int                   `json:"peakAlive"`
	Fielded                int                   `json:"fielded"`
	Reinforcements         int                   `json:"reinforcements"`
	Kills                  int                   `json:"kills"`
	Deaths                 int                   `json:"deaths"`
	Shots                  int                   `json:"shots"`
	Hits                   int                   `json:"hits"`
	Specials               int                   `json:"specials"`
	SpecialEffect          int                   `json:"specialEffect"`
	PowerUps               int                   `json:"powerUps"`
	AverageLifespanSeconds float64               `json:"averageLifespanSeconds"`
	Classes                PerClass[ClassTotals] `json:"classes"`
}

// Runtime is one server's meter over a battle: peaks and averages.
type Runtime struct {
	Runtime           string  `json:"runtime"`
	PeakRSSBytes      uint64  `json:"peakRssBytes"`
	AverageCPUPercent float64 `json:"averageCpuPercent"`
	PeakCPUPercent    float64 `json:"peakCpuPercent"`
	AverageStepMicros float64 `json:"averageStepMicros"`
	PeakStepMicros    float64 `json:"peakStepMicros"`
	PeakTasks         int     `json:"peakTasks"`
	PeakTroops        int     `json:"peakTroops"`
}

// Ace is the troop with the most kills; At is the second of the battle it reached them.
type Ace struct {
	ID      uint32  `json:"id"`
	Tag     string  `json:"tag"`
	Faction Faction `json:"faction"`
	Class   string  `json:"class"`
	Kills   int     `json:"kills"`
	At      float64 `json:"at"`
}

// Veteran is the troop that stayed alive the longest.
type Veteran struct {
	ID      uint32  `json:"id"`
	Tag     string  `json:"tag"`
	Faction Faction `json:"faction"`
	Seconds float64 `json:"seconds"`
}

// Lead is the widest gap in kills and who held it.
type Lead struct {
	Faction Faction `json:"faction"`
	Kills   int     `json:"kills"`
}

// Battle is the battle so far, sent to viewers, served by GET /stats, and saved when it ends. The
// peer's meter and the RTT are left out while the link is down.
type Battle struct {
	ID    int64  `json:"id"`
	Arena string `json:"arena"`
	// Sandstorm is set while the desert's sandstorm blows.
	Sandstorm            bool                `json:"sandstorm"`
	Airdrop              *Airdrop            `json:"airdrop"`
	StartedAt            string              `json:"startedAt"`
	EndsAt               string              `json:"endsAt"`
	LinkUp               bool                `json:"linkUp"`
	LinkRTTMillis        *float64            `json:"linkRttMillis,omitempty"`
	AverageLinkRTTMillis float64             `json:"averageLinkRttMillis"`
	Viewers              int                 `json:"viewers"`
	LeadChanges          int                 `json:"leadChanges"`
	BiggestLead          *Lead               `json:"biggestLead"`
	Factions             map[Faction]Totals  `json:"factions"`
	Ace                  *Ace                `json:"ace"`
	ClassAces            PerClass[*Ace]      `json:"classAces"`
	Veteran              *Veteran            `json:"veteran"`
	Runtime              map[Faction]Runtime `json:"runtime"`
	Meters               map[Faction]Meter   `json:"meters"`
}

// Airdrop is the crate waiting on the map.
type Airdrop struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Kind string  `json:"kind"`
}

// BattleMessage is the battle as a viewer gets it, once a second.
type BattleMessage struct {
	Type string `json:"type"`
	Battle
}

// Hello opens the link in both directions.
type Hello struct {
	Type     string  `json:"type"`
	Protocol int     `json:"protocol"`
	Faction  Faction `json:"faction"`
}

// LeadCount is the lead as Gopherz counts it for both sides.
type LeadCount struct {
	Changes int   `json:"changes"`
	Biggest *Lead `json:"biggest"`
}

// LinkStats is one faction's battle so far, sent over the link once a second and once more, Final,
// when the battle ends.
type LinkStats struct {
	Type      string         `json:"type"`
	Battle    int64          `json:"battle"`
	Process   string         `json:"process"`
	Final     bool           `json:"final"`
	Totals    Totals         `json:"totals"`
	Ace       *Ace           `json:"ace"`
	ClassAces PerClass[*Ace] `json:"classAces"`
	Veteran   *Veteran       `json:"veteran"`
	Viewers   int            `json:"viewers"`
	Meter     Meter          `json:"meter"`
	Runtime   Runtime        `json:"runtime"`
	Lead      *LeadCount     `json:"lead,omitempty"`
}
