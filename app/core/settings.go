package core

// The app's settings file. One JSON file in the user's config folder (Windows: %APPDATA%\PoE Crew\settings.json),
// readable only by the user, because it holds the login token. Nothing is stored anywhere else.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// DefaultServer is empty on purpose: there is no public server (decision 18.12.). The first-start wizard asks for
// the crew's server address; a solo mode without any server is planned (v2/FRAGEN.md, F).
const DefaultServer = ""

// WornItem is a piece a character wears: the text the game copied, and when.
type WornItem struct {
	Text string `json:"text"`
	At   int64  `json:"at"`
}

// CraftPlan is what the player wants on a kind of item, and what it may cost, in exalted orbs.
type CraftPlan struct {
	Base  string   `json:"base"`            // its English name
	Goals []string `json:"goals,omitempty"` // modifiers by their ids in the game's files, in the least tier that is good enough
	Any   []string `json:"any,omitempty"`   // those of them that are a choice
	Need  int      `json:"need,omitempty"`  // and how many of these are enough
	Way   string   `json:"way,omitempty"`   // the way chosen; "": the cheap one
	New   *float64 `json:"new,omitempty"`   // what another plain item costs; nil: not said
	Alone bool     `json:"alone,omitempty"` // there is only this one
	Anew  bool     `json:"anew,omitempty"`  // a new plain one counts even while something on this one is fractured
	Limit float64  `json:"limit,omitempty"` // 0: none
	Spent float64  `json:"spent,omitempty"`
	Done  bool     `json:"done,omitempty"` // the last one had all of it: with the next one the spending starts anew

	Used   []CraftUse `json:"used,omitempty"`   // what Spent went into
	Unseen bool       `json:"unseen,omitempty"` // there were clicks Crew cannot have seen: Spent is partly a guess
	Mean   float64    `json:"mean,omitempty"`   // what all of it costs on average, from the first click on; 0: not known
	Left   float64    `json:"left,omitempty"`   // and what was left of that at the last answer
}

// CraftUse is so many of one currency item; "new" is another plain item.
type CraftUse struct {
	ID string `json:"id"`
	N  int    `json:"n"`
}

// Settings are everything the app remembers between starts.
type Settings struct {
	Server     string `json:"server"`
	Token      string `json:"token,omitempty"`
	DashKey    string `json:"dash_key,omitempty"` // opens the dashboard on this PC (app/desktop/dash.go)
	Lang       string `json:"lang,omitempty"`
	Overlay    bool   `json:"overlay"`     // building block "Overlay & sounds" chosen (decision A)
	UpdateMode string `json:"update_mode"` // "auto" (default) or "notify"
	LogPath    string `json:"log_path,omitempty"`
	// InstalledFrom is the downloaded file the app set itself up from (app/desktop/install.go), until the player has read
	// that it can be deleted.
	InstalledFrom string `json:"installed_from,omitempty"`
	JustUpdated   string `json:"just_updated,omitempty"`  // set after installing an update, cleared when the user saw the notice
	SkipUpdate    string `json:"skip_update,omitempty"`   // a version that did not start here and was taken back: not fetched again
	Solo          bool   `json:"solo,omitempty"`          // solo mode: own local server instead of a crew server (decision F)
	OverlayStyle  int    `json:"overlay_style,omitempty"` // window variant of the overlay prototype (1–3), see webwin_windows.go
	// Overlay & sounds (design: corner, size 50–200 %, opacity 30–100 %, volume 0–100); 0 / "" = the default.
	// Hidden and Muted are what Shift+F8 and Shift+F9 switch; they stay as the player left them.
	OverlayCorner  string `json:"overlay_corner,omitempty"`
	OverlaySize    int    `json:"overlay_size,omitempty"`
	OverlayOpacity int    `json:"overlay_opacity,omitempty"`
	OverlayVolume  int    `json:"overlay_volume,omitempty"`
	OverlayMuted   bool   `json:"overlay_muted,omitempty"`
	OverlayHidden  bool   `json:"overlay_hidden,omitempty"`
	// What the player hears, for themselves only (as version 1 had it; nixny, 23.12.). SoundScope: "" = everyone's
	// cards, "me" = only the player's own, "others" = only the others'. SoundOff: kinds of sound switched off
	// (SoundKinds). A card that loses its sound still shows.
	SoundScope string          `json:"sound_scope,omitempty"`
	SoundOff   map[string]bool `json:"sound_off,omitempty"`
	// SoundFor: whose sounds, for one occasion (SoundEvents: instead of SoundScope) or one kind of sound (SoundKinds:
	// on top of it): "all", "me", "others" or "off" (nixny, 28.12.: not the own death, but the own level-up).
	SoundFor map[string]string `json:"sound_for,omitempty"`
	SoloName string            `json:"solo_name,omitempty"`
	// SoloDiscord: this sign-in's Discord name and picture were handed to the solo server. Once each: what the player
	// changes in the profile afterwards is theirs.
	SoloDiscord bool `json:"solo_discord,omitempty"`
	// Tray icon (Windows): closing the window keeps the app in the notification area unless QuitOnClose; Autostart
	// starts it with Windows (off unless the player turns it on); TrayHint is the one-time notice already shown.
	QuitOnClose bool `json:"quit_on_close,omitempty"`
	// UISoundOff and UIHapticOff switch off the app's own click sounds and the pulses on the Mac's trackpad (web/klick.js);
	// both are on unless switched off.
	UISoundOff  bool `json:"ui_sound_off,omitempty"`
	UIHapticOff bool `json:"ui_haptic_off,omitempty"`
	// UISoundVolume is how loud the click sounds are, 1–100, on top of the volume of everything (OverlayVolume); 0 = the default.
	UISoundVolume int  `json:"ui_sound_volume,omitempty"`
	Autostart     bool `json:"autostart,omitempty"`
	// Hotkeys are the overlay's keys the player chose (show, sound, menu → "Shift+F8" …); missing = default.
	Hotkeys map[string]string `json:"hotkeys,omitempty"`
	// OverlayAnyTime shows the crew's cards also while the game does not run (1.x: "also without PoE").
	OverlayAnyTime bool `json:"overlay_any_time,omitempty"`
	// The tools (app/desktop/tools.go): the league whose prices are shown ("" = the busiest one), the folder of the
	// builds where the player chose one, and whether Discord shows what is played.
	PriceLeague   string            `json:"price_league,omitempty"`
	ItemLang      string            `json:"item_lang,omitempty"` // of the names from the game (app/desktop/itemlang.go): "de", else English
	BuildDir      string            `json:"build_dir,omitempty"`
	BuildOpen     string            `json:"build_open,omitempty"` // the build looked at last
	BuildOf       map[string]string `json:"build_of,omitempty"`   // character (lower case) → its build, if the profile has several (app/desktop/player.go)
	CharIDs       map[string]string `json:"char_ids,omitempty"`   // id → name (lower case) of the profile's characters: a build follows a new name
	MenuFold      string            `json:"menu_fold,omitempty"`  // the glance's row that was folded out last ("-": none)
	DiscordStatus bool              `json:"discord_status,omitempty"`
	CardUsed      bool              `json:"card_used,omitempty"`     // the card of a copied item was shown once: its window comes with the game (app/desktop/itemcard.go)
	CraftBrief    bool              `json:"craft_brief,omitempty"`   // the crafting plan in short, as a table
	CopyCardOff   bool              `json:"copy_card_off,omitempty"` // copying an item in the game does not show its card by itself (app/desktop/itemcopy.go)
	Craft         []CraftPlan       `json:"craft,omitempty"`         // what is wanted on which items, the one used last first (app/desktop/crafthelp.go)
	// Worn is what the characters (lower case) wear, as far as the player has copied it (app/desktop/gear.go).
	Worn map[string][]WornItem `json:"worn,omitempty"`
	// The overlay's settings and its overview were used once: until then each says large how its keys work.
	MenuSeen   bool `json:"menu_seen,omitempty"`
	GlanceSeen bool `json:"glance_seen,omitempty"`
	// LastChar is the character of the last level-up in the game log, for the profile banner of the app window.
	LastChar *CharSeen `json:"last_char,omitempty"`
	// Played are the characters the log named or the player chose, the last one first (app/desktop/player.go).
	Played []string `json:"played,omitempty"`
	// LastAct is where the player is in the campaign, from the area they entered last: the act, 100 after the campaign.
	LastAct int `json:"last_act,omitempty"`
	// ActFrom are the levels on which their character first came to the acts, -1 where that is not known (glance.go actSeen).
	ActFrom  map[int]int `json:"act_from,omitempty"`
	TrayHint bool        `json:"tray_hint,omitempty"`
	// WelcomeSeen: the welcome animation with its tune ran in the app (only once, at the first start; 22.12.).
	WelcomeSeen bool `json:"welcome_seen,omitempty"`
	// Crew without a server (P2P-PLAN.md): data in <settings dir>/p2p, exchange over the tailnet.
	Watcher    bool     `json:"watcher,omitempty"` // only watching: overlay and crew, no game log read or sent
	P2P        bool     `json:"p2p,omitempty"`
	P2PName    string   `json:"p2p_name,omitempty"`
	P2PPort    int      `json:"p2p_port,omitempty"`    // 0 = default port
	P2PPeers   []string `json:"p2p_peers,omitempty"`   // extra addresses to try, e.g. from the invitation
	P2PDiscord bool     `json:"p2p_discord,omitempty"` // this app uses no Tailscale for the crew, only its Discord webhook
	// P2PHeard: whether the others reach this app (app/desktop/p2pheard.go); nil while nothing is known.
	P2PHeard *Heard `json:"p2p_heard,omitempty"`
	// P2PEndedAt: when the creator deleted the crew (unix). Until 60 days later the app still passes the deletion on
	// to members whose app rested (app/desktop/p2pghost.go); 0 otherwise.
	P2PEndedAt int64  `json:"p2p_ended_at,omitempty"`
	P2PPic     string `json:"p2p_pic,omitempty"`     // own picture for a crew without a server (fingerprint); else Discord's
	P2PNameAt  int64  `json:"p2p_name_at,omitempty"` // when the player last changed their name (once a week, as on a server)
	// The creator's standing invitation, shown in the dashboard like a server's join code (30 days, for anyone).
	P2PCode     string  `json:"p2p_code,omitempty"`
	ReportTimes []int64 `json:"report_times,omitempty"` // problem reports sent (at most a few a day, app/desktop/report.go)
	// OBS links of a crew without a server (OBS on this PC; a server keeps its crew's links itself).
	P2PObs []ObsLink `json:"p2p_obs,omitempty"`
	// ObsKept are the OBS and viewer links made in this app, whole: a server and P2PObs keep only their hashes, and a link
	// closed once could not be copied again (nixny, 28.12.).
	ObsKept []ObsKept `json:"obs_kept,omitempty"`
	// Discord login for the crew without a server (app/desktop/discord.go): who, and the picture's fingerprint in the
	// crew's file store. No Discord token is kept.
	DiscordID   string `json:"discord_id,omitempty"`
	DiscordName string `json:"discord_name,omitempty"`
	DiscordPic  string `json:"discord_pic,omitempty"`
	// Tailscale built into the app (TECHNIK-PLAN.md §5): the crew's tagged key and, for Headscale, its server.
	P2PTSKey string `json:"p2p_ts_key,omitempty"`
	// Or the tailnet owner's OAuth client (scopes auth_keys, devices:core): the app then makes a fresh key for every
	// invitation and removes a removed player's device. P2PTSKeyIDs are the invitation keys made, to withdraw them.
	P2PTSOAuth  string   `json:"p2p_ts_oauth,omitempty"`
	P2PTSKeyIDs []string `json:"p2p_ts_key_ids,omitempty"`
	P2PTSLent   bool     `json:"p2p_ts_lent,omitempty"` // P2PTSKey came with an invitation and ends with it: no use for others
	// A crew server that is only in the tailnet: key from the operator's access code (TECHNIK-PLAN.md §7).
	ServerTSKey     string `json:"server_ts_key,omitempty"`
	ServerTSControl string `json:"server_ts_control,omitempty"`
	ServerTSDevice  string `json:"server_ts_device,omitempty"` // end of this device's name there
	P2PTSControl    string `json:"p2p_ts_control,omitempty"`
	// Reading the game log: which file, how far, and the numbering of the events sent to the server.
	LogFile   string `json:"log_file,omitempty"`
	LogOffset int64  `json:"log_offset,omitempty"`
	// LogReadFor says for what the whole game log was last read again: the file, the crew and the player's characters
	// (app/desktop/logread.go). Another one means there is something the old lines were never read for.
	LogReadFor string `json:"log_read_for,omitempty"`
	EventEpoch string `json:"event_epoch,omitempty"`
	EventSeq   int64  `json:"event_seq,omitempty"`
	// What the server has not got yet, with the numbers above. It is in this file on purpose: the place in the log,
	// the numbering and the queue are written in one go, so after any end they fit together. EventQueueFor says
	// whose it is: the server, the account and the crew.
	EventQueue    []SeqEvent `json:"event_queue,omitempty"`
	EventQueueFor string     `json:"event_queue_for,omitempty"`
	ActBest       int        `json:"act_best,omitempty"`
	CampBest      int        `json:"camp_best,omitempty"` // furthest place in the campaign alone (gameplay.Tracker)
	// Counters not yet reported (counters.go in the app): what the next "counters" event adds.
	Counters map[string]int64 `json:"counters,omitempty"`
	// CharSeen: characters found in the game log whose notice the player closed (lower case). The app tells of a
	// new character once, at the top, until the player closes it; after that never again for this one (nixny, 23.12.).
	CharSeen  []string `json:"char_seen,omitempty"`
	Onboarded bool     `json:"onboarded,omitempty"` // the first-start assistant is done or was skipped // furthest place in the campaign so far (package gameplay: act rank)
}

// OverlayLook returns the overlay settings with the defaults filled in: corner, size %, opacity %, volume %.
func (s *Settings) OverlayLook() (corner string, size, opacity, volume int) {
	corner, size, opacity, volume = s.OverlayCorner, s.OverlaySize, s.OverlayOpacity, s.OverlayVolume
	switch corner {
	case "tr", "tl", "br", "bl", "tc", "bc": // corners, and the middle of the top or bottom edge (wish 21.12.)
	default:
		corner = "tr"
	}
	if size == 0 {
		size = 100
	}
	if opacity == 0 {
		opacity = 100
	}
	if volume == 0 {
		volume = 80
	}
	return corner, min(max(size, 50), 200), min(max(opacity, 30), 100), min(max(volume, 1), 100)
}

// ClickVolume is UISoundVolume with the default filled in.
func (s *Settings) ClickVolume() int {
	if s.UISoundVolume == 0 {
		return 70
	}
	return min(max(s.UISoundVolume, 1), 100)
}

// SettingsPath is where the settings live.
func SettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "PoE Crew", "settings.json"), nil
}

// LoadSettings reads the settings, or returns defaults on first start.
//
// A damaged file (hand-edited, cut off by a crash) does not stop the app: it is kept as settings.json.broken and the
// app starts with defaults; the error then is ErrSettingsBroken and the settings are usable.
func LoadSettings(path string) (*Settings, error) {
	s := defaultSettings()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")) // a byte order mark, as some editors write it
	if err := json.Unmarshal(b, s); err != nil {
		os.Rename(path, path+".broken")
		return defaultSettings(), fmt.Errorf("%w: %v", ErrSettingsBroken, err)
	}
	return s, nil
}

// ErrSettingsBroken means the settings file could not be read and was set aside; defaults are used.
var ErrSettingsBroken = errors.New("settings file damaged, starting with defaults")

// DefaultSettings are the settings of a first start (the app's "reset" goes back to them).
func DefaultSettings() *Settings { return defaultSettings() }

// SoundKinds are the kinds of sound a player can switch off for themselves: the songs, the lines read aloud, the
// crew's random fun sounds and the crew's announcer playlists of a death streak.
var SoundKinds = []string{"music", "lines", "fun", "streak"}

// SoundEvents are the occasions whose cards a player can hear from everyone, only themselves, only the others or not.
var SoundEvents = []string{"death", "level", "progress", "map", "record"}

// SoundWhose is whose sounds the player hears for one of SoundEvents or SoundKinds: "all", "me", "others" or "off".
func (s *Settings) SoundWhose(key string) string {
	if v := s.SoundFor[key]; v != "" {
		return v
	}
	if s.SoundOff[key] {
		return "off"
	}
	if s.SoundScope != "" { // the choice for everything at once
		return s.SoundScope
	}
	return "all"
}

// SetSoundWhose keeps that choice; a kind of sound switched off stays where version 2.0.0-test.13 looks for it.
func (s *Settings) SetSoundWhose(key, whose string) {
	kind := slices.Contains(SoundKinds, key)
	if (!kind && !slices.Contains(SoundEvents, key)) || !slices.Contains([]string{"all", "me", "others", "off"}, whose) {
		return
	}
	delete(s.SoundFor, key)
	delete(s.SoundOff, key)
	if s.SoundWhose(key) == whose {
		return // as without a choice of its own
	}
	if kind && whose == "off" {
		if s.SoundOff == nil {
			s.SoundOff = map[string]bool{}
		}
		s.SoundOff[key] = true
		return
	}
	if s.SoundFor == nil {
		s.SoundFor = map[string]string{}
	}
	s.SoundFor[key] = whose
}

func defaultSettings() *Settings {
	return &Settings{Server: DefaultServer, Overlay: true, UpdateMode: "auto"}
}

// Save writes the settings atomically and only readable by the user.
func (s *Settings) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Heard is whether the other members of a crew without a server reach this app at an address.
type Heard struct {
	Crew string `json:"crew"`
	Addr string `json:"addr"`
	Yes  bool   `json:"yes"`
}

// CharSeen is a character as the game log shows it.
type CharSeen struct {
	Name  string `json:"name"`
	Class string `json:"class,omitempty"`
	Level int    `json:"level"`
}

// ObsKept is an OBS or viewer link as it was made here, with the choice of what it shows.
type ObsKept struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// ObsLink is an OBS link made on this PC for a crew without a server. Only the token's hash is kept.
type ObsLink struct {
	ID       string `json:"id"`
	Crew     string `json:"crew"` // the crew it shows; it stops working in another one
	Hash     string `json:"hash"` // hex SHA-256 of the token in the link
	Created  int64  `json:"created"`
	LastUsed int64  `json:"last_used,omitempty"`
	OnlyMe   bool   `json:"only_me,omitempty"` // shows only this player, not the crew
}
