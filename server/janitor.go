// The janitor: housekeeping that runs once an hour.
//
//   - Crews pending deletion are removed for good after the grace period (7 days).
//   - Crews in which nobody played for InactiveDays are marked for deletion (then the same grace applies).
//     Only playing counts (the app reports it); looking at the dashboard does not. From 14 days before,
//     the dashboard and the app show a warning.
//   - Accounts that are in no crew and were not seen for InactiveDays are deleted.
//   - Expired sessions, invites and access codes are dropped; handled complaints about media go after 30 days.
package server

import (
	"time"
)

// inactiveWarnLead is how long before the automatic deletion the warning shows.
const inactiveWarnLead = 14 * 24 * time.Hour

func (s *Server) janitor(stop chan struct{}) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	s.cleanup()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.cleanup()
		}
	}
}

// cleanup does one housekeeping round. Safe to call any time.
func (s *Server) cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	nowU := now.Unix()
	inactive := int64(s.cfg.InactiveDays) * 86400

	for _, cr := range s.st.Crews {
		if inactive > 0 && nowU-cr.lastPlayed() >= inactive { // nobody played for long: gone (warned 14 days ahead)
			s.purgeCrew(cr, "inactive", "")
		}
	}
	if inactive > 0 {
		for _, a := range s.st.Accounts {
			if a.CrewID == "" && nowU-a.LastSeen >= inactive {
				s.deleteAccount(a)
			}
		}
	}
	for k, se := range s.st.Sessions {
		if se.Expires < nowU || s.st.Accounts[se.AccountID] == nil {
			delete(s.st.Sessions, k)
		}
	}
	keep := int64(s.lim.ReportKeep / time.Second)
	var reports []*Report
	for _, rp := range s.st.Reports {
		if !rp.Done || nowU-rp.Created < keep {
			reports = append(reports, rp)
		}
	}
	s.st.Reports = reports
	s.dirty = true
}

// inactiveWarnAt returns when the crew will be deleted for not playing, if that is less than 14 days away; else 0.
func (s *Server) inactiveWarnAt(cr *Crew) int64 {
	if s.cfg.InactiveDays <= 0 || cr.DeletedAt != 0 {
		return 0
	}
	at := cr.lastPlayed() + int64(s.cfg.InactiveDays)*86400
	if at-s.now().Unix() <= int64(inactiveWarnLead/time.Second) {
		return at
	}
	return 0
}

// lastPlayed is when someone of the crew last played; a crew nobody has played in yet counts from its creation.
func (c *Crew) lastPlayed() int64 {
	if c.LastPlayed > c.Created {
		return c.LastPlayed
	}
	return c.Created
}
