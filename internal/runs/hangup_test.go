package runs

import (
	"io"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type idleModel struct{ started chan struct{} }

func (m idleModel) Init() tea.Cmd                       { close(m.started); return nil }
func (m idleModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m idleModel) View() tea.View                      { return tea.NewView("") }

func TestQuitOnHangup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGHUP to send")
	}
	model := idleModel{started: make(chan struct{})}
	p := tea.NewProgram(model, tea.WithInput(nil), tea.WithOutput(io.Discard))
	defer quitOnHangup(p)()
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	<-model.started

	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := self.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() = %v, want a normal end", err)
		}
	case <-time.After(5 * time.Second):
		p.Kill()
		t.Fatal("the program goes on after SIGHUP")
	}
}
