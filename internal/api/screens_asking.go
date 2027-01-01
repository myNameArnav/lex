package api

import (
	"errors"
	"time"

	"lex/internal/screens"
)

// "Still watching?": after unattendedMax titles that started by themselves
// the TV gets its screen back, and the remote offers the next title for a
// while. The TV can't be asked: its player is gone by then.

// screenAsk is how long the remote offers it. A variable for the tests.
var screenAsk = 10 * time.Minute

const stateAsking = "asking"

var errAsking = errors.New("that title is over. Play the next one, or stop")

// stillThere is called when a title ended, and returns whether to go on to
// the next. That may take someone to ask for it first.
func (p *screenPlay) stillThere() (ok bool, failed *screens.Status) {
	p.mu.Lock()
	ask := p.req.Autoplay && !p.advance && p.alone >= unattendedMax && p.following != nil
	conn := p.conn
	if ask {
		p.setLocked(stateAsking, p.positionLocked())
	}
	p.mu.Unlock()
	if !ask {
		return true, nil
	}
	conn.Stop()
	conn.Close()
	give := time.NewTimer(screenAsk)
	defer give.Stop()
	for {
		select {
		case <-p.quit:
			return false, nil
		case <-give.C:
			return false, nil
		case <-p.signal:
		}
		p.mu.Lock()
		p.reports = nil
		ok = p.advance
		p.mu.Unlock()
		if ok {
			break
		}
	}
	// It may have gone to sleep, or to something else, since.
	conn, err := screens.DialAwake(p.dev, p.push)
	if err != nil {
		return false, &screens.Status{State: screens.Failed, Reason: "couldn't connect to " + p.dev.Name}
	}
	p.mu.Lock()
	p.conn = conn
	p.mu.Unlock()
	if busy := conn.Busy(); busy != "" {
		conn.Close() // so that giving up doesn't stop that
		return false, &screens.Status{State: screens.Failed, Reason: p.dev.Name + " is showing " + busy + " now. Start the title again to replace it"}
	}
	return true, nil
}

// asking reports whether the TV has its screen back and the remote only
// offers to go on.
func (p *screenPlay) asking() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state == stateAsking
}
