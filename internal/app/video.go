package app

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	ntpicture "nimbleterminal.dev/ntpicture"
	"nimbleterminal.dev/ntvideo"

	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/gloss/internal/i18n"
)

// videoSeek is how far ← and → move in a video.
const videoSeek = 5 * time.Second

// showVideo plays a loaded video in the body, through ntvideo: paused on its
// first frame until Space, with a scrub bar on its last row. Its picture
// shares the pager's terminal session and image IDs.
func (m *Model) showVideo(v document.Result, cleanup tea.Cmd) tea.Cmd {
	if m.video != nil {
		cleanup = tea.Batch(cleanup, m.clearVideo())
	}
	m.source = nil
	m.videoInfo = v.Video
	source := v.Video.Path
	if v.Video.URL != "" {
		source = v.Video.URL // In the browser: the file the page holds.
	}
	// The subtitle files beside it; the first is shown, and c changes track.
	media := ntvideo.Source{URL: source}
	for i, sub := range v.Video.Subtitles {
		file := sub.Path
		if v.Video.URL != "" {
			file = sub.URL
		}
		media.Captions = append(media.Captions, ntvideo.Caption{Source: file, Label: sub.Label(), Language: sub.Language, Default: i == 0})
	}
	videoOpts := []ntvideo.Option{
		ntvideo.WithMedia(media),
		// In the browser, the page's host lays a <video> over the cells;
		// gloss keeps the keys and draws the scrub bar, so it has no
		// controls of its own. Natively these change nothing.
		ntvideo.WithHost("terminal"),
		ntvideo.WithNativeControls(false),
		ntvideo.WithPoster(v.Image),
		ntvideo.WithAutoplay(false),
		ntvideo.WithScrubber(true),
		ntvideo.WithRenderMode(m.videoRenderMode()),
		// Subtitles drawn into half-blocks cannot be read: glyphs get them
		// as text over the picture (updateVideo keeps this in step).
		ntvideo.WithNativeCaptionOverlay(!m.kitty),
		ntvideo.WithTerminalSession(m.terminal),
		ntvideo.WithImageIDAllocator(ntpicture.NextImageID),
		ntvideo.WithKittyMedium(ntpicture.KittyMediumSharedMemory),
		ntvideo.WithWidth(m.width), ntvideo.WithHeight(m.bodyHeight()),
	}
	if m.opts.VideoSandbox && v.Video.URL == "" {
		if opt := videoWorkerOption(); opt != nil {
			videoOpts = append(videoOpts, opt)
		}
	}
	m.video = ntvideo.New(videoOpts...)
	m.keepLayer()
	if at := m.savedVideoAt; at > 0 {
		m.video.Seek(at) // Where the menu, a reload or --at left it.
	}
	m.savedVideoAt = 0
	return tea.Sequence(cleanup, m.video.Init(), m.layoutVideo())
}

// videoRenderMode is how the video is drawn: as the terminal allows, until
// g or --render chooses.
func (m *Model) videoRenderMode() ntvideo.RenderMode {
	switch {
	case m.autoKitty:
		return ntvideo.RenderAuto
	case m.kitty:
		return ntvideo.RenderRaster
	}
	return ntvideo.RenderGlyph
}

// layoutVideo puts the video over the body, under any prompt above it.
func (m *Model) layoutVideo() tea.Cmd {
	if m.video == nil {
		return nil
	}
	top := 0
	if m.opts.PromptTop {
		top = m.promptHeight()
	}
	return m.video.SetBounds(ntvideo.CellRect{X: 0, Y: top, Cols: m.width, Rows: m.bodyHeight()})
}

// clearVideo stops the video and takes its picture down, then frees the
// browser's URL for it, which must outlive the video.
func (m *Model) clearVideo() tea.Cmd {
	if m.video == nil {
		return nil
	}
	video, info := m.video, m.videoInfo
	m.video, m.videoInfo = nil, nil
	closed := video.Close()
	if info == nil || info.Revoke == nil {
		return closed
	}
	return tea.Sequence(closed, func() tea.Msg { info.Revoke(); return nil })
}

// updateVideo passes a message to the video, and shows or hides it as the
// screen does: help, the menu and the app chooser cover it, and pause it.
func (m *Model) updateVideo(msg tea.Msg) tea.Cmd {
	if m.video == nil {
		return nil
	}
	visible := m.screen == screenDocument && !m.help && !m.suspended && m.openWithPicker == nil
	cmd := m.video.SetVisible(visible)
	m.video.SetNativeCaptionOverlay(m.video.Transport() == "glyph")
	if click, ok := msg.(tea.MouseClickMsg); ok && click.Button == tea.MouseRight {
		return cmd // The menu's, not a seek.
	}
	if _, mouse := msg.(tea.MouseMsg); mouse {
		// Its bounds, and so its scrub bar, are in the terminal's cells.
		if !visible || m.layer != layerNone {
			return cmd
		}
	}
	return tea.Batch(cmd, m.video.Update(msg))
}

// videoKey gives the video its keys: Space plays and pauses, ← and → seek,
// Home goes back to the start.
func (m *Model) videoKey(k string) (tea.Cmd, bool) {
	if m.video == nil {
		return nil, false
	}
	s := m.video.Status()
	switch k {
	case "space":
		switch s.State {
		case ntvideo.Playing, ntvideo.Buffering:
			m.video.Pause()
		default:
			// At the end (mpv keeps the last frame, paused), start again.
			if s.State == ntvideo.Ended || s.Duration > 0 && s.CurrentTime >= s.Duration-time.Second/10 {
				m.video.Seek(0)
			}
			m.video.Play()
		}
		return nil, true
	case "left", "h":
		m.video.Seek(max(0, s.CurrentTime-videoSeek))
		return nil, true
	case "right", "l":
		at := s.CurrentTime + videoSeek
		if s.Duration > 0 {
			at = min(at, s.Duration)
		}
		m.video.Seek(at)
		return nil, true
	case "home":
		m.video.Seek(0)
		return nil, true
	case "c":
		m.nextSubtitles(s.CaptionTracks)
		return nil, true
	}
	return nil, false
}

// nextSubtitles shows the track after the one shown, or none after the last,
// and the first again after none: files beside the video, and its own.
func (m *Model) nextSubtitles(tracks []ntvideo.Track) {
	if len(tracks) == 0 {
		m.note = i18n.T("app.video.noSubtitles", "no subtitles")
		return
	}
	next := 0
	for i, t := range tracks {
		if t.Selected {
			next = i + 1
		}
	}
	if next == len(tracks) {
		m.video.SelectCaptionTrack("")
		m.note = i18n.T("app.video.subtitlesOff", "subtitles off")
		return
	}
	m.video.SelectCaptionTrack(tracks[next].ID)
	m.note = i18n.Tf("app.video.subtitlesOn", "subtitles: %s", safe(trackName(tracks[next])))
}

// trackName is what a subtitle track is called: its label, else its language.
func trackName(t ntvideo.Track) string {
	switch {
	case t.Label != "":
		return t.Label
	case t.Language != "":
		return t.Language
	}
	return i18n.Tf("app.video.track", "track %s", t.ID)
}

// videoStateLabel names a player's state in the language in use.
func videoStateLabel(s ntvideo.State) string {
	switch s {
	case ntvideo.Idle:
		return i18n.T("app.video.idle", "idle")
	case ntvideo.Loading:
		return i18n.T("app.video.loading", "loading")
	case ntvideo.Paused:
		return i18n.T("app.video.paused", "paused")
	case ntvideo.Playing:
		return i18n.T("app.video.playing", "playing")
	case ntvideo.Buffering:
		return i18n.T("app.video.buffering", "buffering")
	case ntvideo.Ended:
		return i18n.T("app.video.ended", "ended")
	case ntvideo.Failed:
		return i18n.T("app.video.failed", "failed")
	case ntvideo.Closed:
		return i18n.T("app.video.closed", "closed")
	}
	return string(s)
}

// videoDetail is the status line's account of the video.
func (m *Model) videoDetail() string {
	s := m.video.Status()
	detail := fmt.Sprintf("VIDEO · %s", document.Clock(s.CurrentTime))
	if s.Duration > 0 {
		detail += "/" + document.Clock(s.Duration)
	}
	state := videoStateLabel(s.State)
	if s.Err != nil {
		state = s.Err.Error()
	}
	for _, t := range s.CaptionTracks {
		if t.Selected {
			detail += " · " + i18n.Tf("app.video.subtitles", "subtitles %s", safe(trackName(t)))
		}
	}
	return detail + " · " + state
}
