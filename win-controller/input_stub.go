//go:build !windows

package main

import "sync"

type MockInputInjector struct {
	mu          sync.Mutex
	heldKeys    map[string]bool
	heldButtons map[string]bool
	Events      []string
}

func NewInputInjector() InputInjector {
	return &MockInputInjector{
		heldKeys:    make(map[string]bool),
		heldButtons: make(map[string]bool),
	}
}

func (m *MockInputInjector) SendKey(key string, pressed bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pressed {
		m.heldKeys[key] = true
		m.Events = append(m.Events, "KD:"+key)
	} else {
		delete(m.heldKeys, key)
		m.Events = append(m.Events, "KU:"+key)
	}
	return true
}

func (m *MockInputInjector) SendMouseMove(dx, dy int) bool {
	if dx == 0 && dy == 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Events = append(m.Events, "MM")
	return true
}

func (m *MockInputInjector) SendMouseBtn(button string, pressed bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pressed {
		m.heldButtons[button] = true
		m.Events = append(m.Events, "MD:"+button)
	} else {
		delete(m.heldButtons, button)
		m.Events = append(m.Events, "MU:"+button)
	}
	return true
}

func (m *MockInputInjector) IsButtonHeld(button string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.heldButtons[button]
}

func (m *MockInputInjector) ElevateProcessPriority() {}

func (m *MockInputInjector) IsRobloxForeground() bool { return true }

func (m *MockInputInjector) SendText(text string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Events = append(m.Events, "TXT:"+text)
	return len(text)
}

func (m *MockInputInjector) ReleaseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.heldKeys {
		m.Events = append(m.Events, "KU:"+k)
		delete(m.heldKeys, k)
	}
	for b := range m.heldButtons {
		m.Events = append(m.Events, "MU:"+b)
		delete(m.heldButtons, b)
	}
}

func (m *MockInputInjector) SendWheel(delta int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Events = append(m.Events, "WHEEL")
	return true
}
func (m *MockInputInjector) Foreground() AppContext { return classifyContext("Roblox", 1) }
func (m *MockInputInjector) Launch(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Events = append(m.Events, "LAUNCH:"+id)
	return nil
}
func (m *MockInputInjector) System(action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Events = append(m.Events, "SYSTEM:"+action)
	return nil
}
