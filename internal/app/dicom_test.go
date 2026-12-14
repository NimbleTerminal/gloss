package app

import (
	"image"
	"testing"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/ntdicom"
	"nimbleterminal.dev/ntdicom/widget"
)

func TestDICOMMouseOrbit(t *testing.T) {
	m := viewing(t, Options{Files: []string{"slice.dcm"}}, "dicom")
	plane := image.NewGray(image.Rect(0, 0, 2, 2))
	vol, err := ntdicom.NewVolume([]*image.Gray{plane, plane}, 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	model, err := widget.New([]*ntdicom.Volume{vol})
	if err != nil {
		t.Fatal(err)
	}
	m.scan = &scanView{}
	v := m.viewer()
	if cmd := v.update(stacksReady{owner: &scanView{}, model: model}); cmd != nil || m.scan.model != nil {
		t.Fatal("stale reply accepted")
	}
	m.Update(v.update(stacksReady{owner: m.scan, model: model})())
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("drag reporting disabled")
	}
	before := m.source
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 10, Y: 5})
	drag := v.update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 16, Y: 7})
	if drag == nil {
		t.Fatal("missing projection")
	}
	m.Update(drag())
	if m.source == before || m.source != model.Frame() {
		t.Fatal("frame not presented")
	}
}

func TestDICOMWheelFiles(t *testing.T) {
	for _, tc := range []struct {
		button tea.MouseButton
		key    string
		want   int
	}{
		{tea.MouseWheelUp, "[", 0}, {tea.MouseWheelDown, "]", 2},
	} {
		for _, wheel := range []bool{false, true} {
			m := viewing(t, Options{Files: []string{"a.dcm", "b.dcm", "c.dcm"}}, "dicom")
			m.index = 1
			if m.View().MouseMode != tea.MouseModeCellMotion {
				t.Fatal("wheel reporting disabled")
			}
			m.Update(tea.MouseWheelMsg{Button: tc.button, Y: m.bodyHeight()})
			m.Update(tea.MouseWheelMsg{Button: tc.button, Mod: tea.ModCtrl})
			if m.index != 1 {
				t.Fatal("unexpected file switch")
			}
			if wheel {
				m.Update(tea.MouseWheelMsg{Button: tc.button, X: 3, Y: 2})
			} else {
				m.Update(press(tc.key))
			}
			if m.index != tc.want {
				t.Fatalf("wheel=%v %s: index %d", wheel, tc.key, m.index)
			}
		}
	}
}

func TestDICOMScrollKeepsPicture(t *testing.T) {
	for _, render := range []string{"kitty", "glyph"} {
		t.Run(render, func(t *testing.T) {
			m := viewing(t, Options{Files: []string{"a.dcm", "b.dcm", "c.dcm"}}, "dicom")
			m.kitty = render == "kitty"
			first := image.NewGray(image.Rect(0, 0, 64, 64))
			m.source = first
			drainAnimation(t, m, m.refreshImage())
			pic, body := m.still.pic, m.pictureView()
			if body == "" || !m.hasPictureFront() {
				t.Fatal("missing first frame")
			}
			for i := 1; i <= 2; i++ {
				m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 3, Y: 2})
				got, mouse := m.body(m.width, m.bodyHeight())
				if m.index != i || !m.loading || m.still == nil || m.still.pic != pic || m.pictureView() != body || mouse != tea.MouseModeCellMotion || got == "" {
					t.Fatalf("wheel %d dropped the picture or mouse reporting", i)
				}
			}
			second := image.NewGray(first.Rect)
			for i := range second.Pix {
				second.Pix[i] = 255
			}
			m.loaded(document.Result{Generation: m.generation - 1, Kind: "dicom", Image: first})
			if !m.loading {
				t.Fatal("superseded load accepted")
			}
			cmd := m.loaded(document.Result{Generation: m.generation, Kind: "dicom", Image: second})
			if m.pictureView() != body || m.still.front != first {
				t.Fatal("old slice lost during preparation")
			}
			drainAnimation(t, m, cmd)
			if m.still.front != second || m.still.pic != pic || m.pictureBusy() {
				t.Fatal("final slice not displayed")
			}
			if m.kitty && m.pictureView() != body {
				t.Fatal("Kitty grid replaced for same-sized slice")
			}
			m.switchFile(-1)
			drainAnimation(t, m, m.loaded(document.Result{Generation: m.generation, Err: document.ErrUnsupported}))
			if m.still != nil || m.hasPictureFront() {
				t.Fatal("failed load left a stale image")
			}
		})
	}
}
