package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func imageScreen(t *testing.T) (*screen, agent.Message) {
	t.Helper()
	log, _, err := session.Open("", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	c := chat.New(echo{}, echo{}, log, nil)
	s := newScreen(t.Context(), env.Options{Model: "demo", Provider: "test"}, c, log, nil)
	src := image.NewRGBA(image.Rect(0, 0, 320, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 320; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x % 255), B: uint8(y), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	b := agent.Block{Type: "image", MIMEType: "image/png", Data: base64.StdEncoding.EncodeToString(buf.Bytes())}
	m := agent.Message{Role: "user", Content: append(agent.Text("literal [image]"), b)}
	s.message(m)
	s.refresh(true)
	return s, m
}

func TestImageViewport(t *testing.T) {
	s, m := imageScreen(t)
	s.resize(80, 35)
	view := s.View()
	if len(view.Images) != 1 || view.Images[0].Width != 60 || view.Images[0].Height != 15 || view.Images[0].Y != 3 {
		t.Fatal(view.Images)
	}
	first := view.Images[0].Image
	s.resize(32, 22)
	view = s.View()
	if len(view.Images) != 1 || view.Images[0].Width != 32 || view.Images[0].Height != 8 ||
		view.Images[0].Image != first {
		t.Fatal("resize decoded or misplaced the image", view.Images)
	}
	s.completion = &completion{items: []suggestion{{text: "one"}, {text: "two"}}}
	if clip := s.View().Images[0].Clip; clip.Min.Y != 1 || clip.Max.Y != 1+s.view.Height()-2 {
		t.Fatal(clip)
	}
	s.completion = nil
	s.transcript.WriteString(strings.Repeat("extra\n", 30))
	s.refresh(true)
	if len(s.View().Images) != 0 || s.pictures[0].pixels != nil {
		t.Fatal("hidden picture retained")
	}
	s.view.SetYOffset(5)
	view = s.View()
	if len(view.Images) != 1 || view.Images[0].Y != -2 || view.Images[0].Clip.Min.Y != 1 {
		t.Fatal(view.Images)
	}
	s.searching = true
	s.query = "image"
	s.refresh(false)
	if s.matches != 2 || len(s.View().Images) != 0 {
		t.Fatal(s.matches)
	}
	s.searching = false
	s.resize(100, 40)
	s.redrawCompaction(&agent.Compaction{Kept: []agent.Message{m}, Summary: "summary"})
	view = s.View()
	if len(view.Images) != 1 || view.Images[0].Y != 10 {
		t.Fatal("compaction offset", view.Images)
	}
	s.restore()
	if len(s.View().Images) != 0 || len(s.pictures) != 0 {
		t.Fatal("stale images in restored chat")
	}
}

type imageFrame struct{ frame tea.View }

func (m imageFrame) Init() tea.Cmd  { return tea.RequestImageSupport }
func (m imageFrame) View() tea.View { return m.frame }
func (m imageFrame) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.ImageSupportMsg); ok {
		return m, tea.Quit
	}
	return m, nil
}

func TestTerminalImageProtocols(t *testing.T) {
	s, _ := imageScreen(t)
	s.resize(80, 35)
	for _, tc := range []struct {
		protocol tea.ImageProtocol
		want     string
	}{
		{tea.ImageProtocolKitty, "a=T"},
		{tea.ImageProtocolITerm2, "\x1b]1337;File="},
		{tea.ImageProtocolSixel, "\x1bP0;1q"},
		{tea.ImageProtocolHalfBlocks, "▀"},
	} {
		t.Run(tc.protocol.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var out bytes.Buffer
			p := tea.NewProgram(imageFrame{s.View()}, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(&out),
				tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithColorProfile(colorprofile.TrueColor),
				tea.WithWindowSize(80, 35), tea.WithoutSignals(), tea.WithImageProtocol(tc.protocol))
			if _, err := p.Run(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(out.Bytes(), []byte(tc.want)) {
				t.Fatalf("missing %q in %d bytes", tc.want, out.Len())
			}
		})
	}
}
