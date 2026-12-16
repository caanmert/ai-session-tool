package main

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"time"
)

// chatWatchEvery is how often the open conversations of machines the window
// does not show are read, for their alerts and the Dock badge.
const chatWatchEvery = 10 * time.Second

// sentChats remembers the last list sent per machine, so only changes go to
// the window.
type sentChats struct {
	mu    sync.Mutex
	lists map[string][]byte
	// tried are machines the app has looked at once since it started.
	tried map[string]bool
}

// watchChats sends the window the open conversations of every machine it
// does not show, This Mac included, as machine:chats. A machine with open
// conversations is kept connected; at start each machine is looked at once,
// quietly, so alerts come from machines the window has not shown yet.
func (a *App) watchChats(ctx context.Context) {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		a.readChats(ctx)
		timer.Reset(chatWatchEvery)
	}
}

func (a *App) readChats(ctx context.Context) {
	m := a.machines
	m.mu.Lock()
	shown := m.shown
	m.mu.Unlock()
	if shown != localMachine && a.workspace != nil {
		if chats, err := a.workspace.ListChats(); err == nil {
			raw, _ := json.Marshal(chats)
			a.sendChats(localMachine, raw)
		}
	}
	list, err := m.store.List()
	if err != nil {
		return
	}
	for _, machine := range list {
		id := machine.ID
		if id == shown {
			continue
		}
		m.mu.Lock()
		conn := m.conns[id]
		busy := m.retries[id] != nil || m.dialing[id] != nil
		m.mu.Unlock()
		if conn == nil {
			if !busy && a.chatsSent().firstLook(id) {
				// A quiet look: no questions, and a failure stays quiet.
				go func() {
					if _, err := m.connect(ctx, id); err == nil {
						a.readMachineChats(ctx, id)
					}
				}()
			}
			continue
		}
		a.readMachineChats(ctx, id)
	}
}

// readMachineChats reads one machine's open conversations and keeps it
// connected only while there are some.
func (a *App) readMachineChats(ctx context.Context, id string) {
	m := a.machines
	m.mu.Lock()
	conn := m.conns[id]
	m.mu.Unlock()
	if conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := conn.Call(ctx, "ListChats")
	if err != nil {
		return
	}
	var chats []json.RawMessage
	if json.Unmarshal(raw, &chats) != nil {
		return
	}
	a.sendChats(id, raw)
	m.setOpen(id, len(chats) > 0)
}

func (a *App) chatsSent() *sentChats {
	a.sentOnce.Do(func() {
		a.sent = &sentChats{lists: map[string][]byte{}, tried: map[string]bool{}}
	})
	return a.sent
}

func (s *sentChats) firstLook(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tried[id] {
		return false
	}
	s.tried[id] = true
	return true
}

func (a *App) sendChats(id string, raw json.RawMessage) {
	sent := a.chatsSent()
	sent.mu.Lock()
	same := bytes.Equal(sent.lists[id], raw)
	sent.lists[id] = raw
	sent.mu.Unlock()
	if !same {
		a.machines.emit("machine:chats", map[string]any{"machine": id, "chats": raw})
	}
}

// forgetChats is called when the window shows a machine: its list is sent
// again once the window moves on.
func (a *App) forgetChats(id string) {
	sent := a.chatsSent()
	sent.mu.Lock()
	delete(sent.lists, id)
	sent.mu.Unlock()
}
