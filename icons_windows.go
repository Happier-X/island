package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const toolbarIconHeader = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">`

func parseToolbarIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(toolbarIconHeader + body + `</svg>`))
}

var toolbarIcons = map[string]*ui.SVG{
	"copy":        parseToolbarIcon(`<rect x="8" y="8" width="12" height="12" rx="2.5"/><path d="M16 8V6.5A2.5 2.5 0 0 0 13.5 4h-7A2.5 2.5 0 0 0 4 6.5v7A2.5 2.5 0 0 0 6.5 16H8"/>`),
	"pin":         parseToolbarIcon(`<path d="M9 4h6l-1 5 3 3v2H7v-2l3-3-1-5Z"/><path d="M12 14v6"/>`),
	"save":        parseToolbarIcon(`<path d="M5 4h11l3 3v12a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1Z"/><path d="M8 4v5h7V4"/><path d="M8 20v-6h8v6"/>`),
	"quickSave":   parseToolbarIcon(`<path d="M13 2 4.5 13H11l-1 9 9-12h-6.5L13 2Z"/>`),
	"ocr":         parseToolbarIcon(`<path d="M4 8V6a2 2 0 0 1 2-2h2M16 4h2a2 2 0 0 1 2 2v2M20 16v2a2 2 0 0 1-2 2h-2M8 20H6a2 2 0 0 1-2-2v-2"/><path d="m8.5 17 3.5-10 3.5 10M9.8 13.5h4.4"/>`),
	"editWindow":  parseToolbarIcon(`<path d="M11 20H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h6"/><path d="m15.5 4.5 3 3L11 15l-4 1 1-4 7.5-7.5Z"/>`),
	"crop":        parseToolbarIcon(`<path d="M6 3v13a2 2 0 0 0 2 2h13"/><path d="M3 6h13a2 2 0 0 1 2 2v13"/>`),
	"annotate":    parseToolbarIcon(`<path d="M17 3a2.83 2.83 0 0 1 4 4L7.5 20.5 3 22l1.5-4.5L17 3Z"/><path d="m15 5 4 4"/>`),
	"longCapture": parseToolbarIcon(`<rect x="7" y="3" width="10" height="18" rx="2.5"/><path d="M12 7v8m-3-3 3 3 3-3"/>`),
	"video":       parseToolbarIcon(`<rect x="3" y="6" width="13" height="12" rx="2.5"/><path d="m16 10 5-3v10l-5-3"/>`),
	"close":       parseToolbarIcon(`<path d="M6 6l12 12M18 6 6 18"/>`),
	"pen":         parseToolbarIcon(`<path d="M14 4.5 19.5 10"/><path d="M13.5 5.5 18.5 10.5 10 19H5v-5L13.5 5.5Z"/><path d="M5 19c3.5.5 5-1.5 6-3"/>`),
	"highlighter": parseToolbarIcon(`<path d="M15.5 3.5 20.5 8.5 12 17H6l-2-2 11.5-11.5Z"/><path d="M7.5 15.5 12 11"/><path d="M4 21h10"/>`),
	"arrow":       parseToolbarIcon(`<path d="M5 19 19 5"/><path d="M11 5h8v8"/>`),
	"rect":        parseToolbarIcon(`<rect x="4" y="5" width="16" height="14" rx="2"/>`),
	"ellipse":     parseToolbarIcon(`<ellipse cx="12" cy="12" rx="8.5" ry="6.5"/>`),
	"mosaic":      parseToolbarIcon(`<rect x="4" y="4" width="16" height="16" rx="2"/><path d="M9.33 4v16M14.67 4v16M4 9.33h16M4 14.67h16"/><rect x="5.2" y="14.8" width="3.2" height="3.2" fill="currentColor" stroke="none"/><rect x="15.6" y="5.2" width="3.2" height="3.2" fill="currentColor" stroke="none"/><rect x="10.4" y="9.4" width="3.2" height="3.2" fill="currentColor" stroke="none"/>`),
	"text":        parseToolbarIcon(`<path d="M5 6V4h14v2"/><path d="M12 4v16"/><path d="M9 20h6"/>`),
	"dropper":     parseToolbarIcon(`<path d="M19 3a2.1 2.1 0 0 1 3 3l-3 3-3-3 3-3Z"/><path d="m16 6-9 9-1 4 4-1 9-9"/>`),
	"rotate":      parseToolbarIcon(`<path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/>`),
	"undo":        parseToolbarIcon(`<path d="M9 14 4 9l5-5"/><path d="M4 9h10a6 6 0 0 1 0 12h-3"/>`),
	"redo":        parseToolbarIcon(`<path d="m15 14 5-5-5-5"/><path d="M20 9H10a6 6 0 0 0 0 12h3"/>`),
	"trash":       parseToolbarIcon(`<path d="M4 7h16"/><path d="M9 7V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/><path d="M6 7l1 13h10l1-13"/><path d="M10 11v5M14 11v5"/>`),
	"strokeWidth": parseToolbarIcon(`<path d="M4 6h16" stroke-width="1.4"/><path d="M4 12h16" stroke-width="2.4"/><path d="M4 18h16" stroke-width="3.8"/>`),
	"zoom":        parseToolbarIcon(`<circle cx="10.5" cy="10.5" r="6.5"/><path d="m15.5 15.5 5 5"/>`),
	"music":       parseToolbarIcon(`<path d="M9 17V5l10-2v12"/><circle cx="6.5" cy="17.5" r="2.5"/><circle cx="16.5" cy="15.5" r="2.5"/>`),
	"play":        parseToolbarIcon(`<path d="m8 5 11 7-11 7V5Z" fill="currentColor" stroke="none"/>`),
	"pause":       parseToolbarIcon(`<rect x="7" y="5" width="3.5" height="14" rx="1" fill="currentColor" stroke="none"/><rect x="13.5" y="5" width="3.5" height="14" rx="1" fill="currentColor" stroke="none"/>`),
	"next":        parseToolbarIcon(`<path d="m6 5 9 7-9 7V5Z" fill="currentColor" stroke="none"/><path d="M18 5v14"/>`),
	"previous":    parseToolbarIcon(`<path d="m18 5-9 7 9 7V5Z" fill="currentColor" stroke="none"/><path d="M6 5v14"/>`),
	"volume":      parseToolbarIcon(`<path d="M4 10h4l5-4v12l-5-4H4v-4Z"/><path d="M16 9a4 4 0 0 1 0 6"/><path d="M18.5 6.5a7.5 7.5 0 0 1 0 11"/>`),
	"volumeMute":  parseToolbarIcon(`<path d="M4 10h4l5-4v12l-5-4H4v-4Z"/><path d="m16 9 5 6M21 9l-5 6"/>`),
	"battery":     parseToolbarIcon(`<rect x="3" y="7" width="16" height="10" rx="2.5"/><path d="M21 10v4"/><rect x="5.5" y="9.5" width="8" height="5" rx="1" fill="currentColor" stroke="none"/>`),
	"plug":        parseToolbarIcon(`<path d="M9 3v5M15 3v5M7 8h10v3a5 5 0 0 1-10 0V8ZM12 16v5"/>`),
	"wifi":        parseToolbarIcon(`<path d="M3 9a13.5 13.5 0 0 1 18 0M6.5 12.5a8.5 8.5 0 0 1 11 0M10 16a3.5 3.5 0 0 1 4 0"/><circle cx="12" cy="19" r="1" fill="currentColor" stroke="none"/>`),
	"wifiOff":     parseToolbarIcon(`<path d="m3 3 18 18"/><path d="M3 9a13.5 13.5 0 0 1 4-2.6M10.5 6.2A13.5 13.5 0 0 1 21 9M7.5 12.8a8.5 8.5 0 0 1 2.2-1.4M12.8 11.4a8.5 8.5 0 0 1 4.7 1.1M10.2 16.2a3.5 3.5 0 0 1 3.6-.2"/><circle cx="12" cy="19" r="1" fill="currentColor" stroke="none"/>`),
	"activity":    parseToolbarIcon(`<path d="M3 12h4l2.5-7 5 14L17 12h4"/>`),
	"check":       parseToolbarIcon(`<path d="m5 12.5 4.5 4.5L19 7.5"/>`),
	"alert":       parseToolbarIcon(`<path d="M12 4 3.5 19h17L12 4Z"/><path d="M12 9.5v4.5M12 16.8v.2"/>`),
}

var (
	iconButtonBase = s.Of(
		s.Width(32), s.Height(30), s.Radius(8),
		s.Cursor(s.CursorPointer), s.TextColor(textColor),
		s.Hover(s.Background(buttonFill)),
		s.Pressed(s.Background(s.Hex("#343438"))),
	)
	iconButtonValueBase = s.Of(
		s.Height(30), s.Padding(6, 8), s.Radius(8), s.Gap(5),
		s.Cursor(s.CursorPointer), s.TextColor(textColor),
		s.Hover(s.Background(buttonFill)),
		s.Pressed(s.Background(s.Hex("#343438"))),
	)
	iconButtonChecked = s.Checked(s.Background(s.Hex("#302A40")), s.TextColor(accent))
)

func toolbarIconButton(iconName, label string) ui.Element {
	icon, ok := toolbarIcons[iconName]
	if !ok {
		panic("unknown toolbar icon: " + iconName)
	}
	return ui.ButtonBase().Label(label).Tooltip(label).Style(iconButtonBase).
		Children(func() { ui.Icon(icon).Style(s.Width(18), s.Height(18)) })
}

func toolbarToolButton(tool markupTool, selected func() bool) ui.Element {
	return toolbarIconButton(markupToolIcon(tool), string(tool)).
		Role(ui.RoleToggleButton).Checked(selected).Style(iconButtonChecked)
}

func toolbarIconValueButton(iconName, label string, tip, value func() string) ui.Element {
	icon, ok := toolbarIcons[iconName]
	if !ok {
		panic("unknown toolbar icon: " + iconName)
	}
	return ui.ButtonBase().Label(label).Tooltip(tip).Style(iconButtonValueBase).
		Children(func() {
			ui.Icon(icon).Style(s.Width(17), s.Height(17))
			ui.Text(value).Style(s.FontSize(11))
		})
}

func toolbarColorButton(label, name string, ink *ui.Signal[int]) ui.Element {
	return ui.ButtonBase().Label(label).
		Tooltip(func() string { return name + "：" + markupColors[ink.Get()].name + "（点击切换）" }).
		Style(iconButtonBase).
		Children(func() {
			ui.Box().Style(s.Width(15), s.Height(15), s.Radius(8),
				s.Background(func() s.Color {
					c := markupColors[ink.Get()].ink
					return s.RGBA(c.R, c.G, c.B, 1)
				}),
				s.BorderWidth(1), s.BorderColor(s.Hex("#FFFFFF88")))
		}).
		OnClick(func() { ink.Set((ink.Peek() + 1) % len(markupColors)) })
}

func markupToolIcon(tool markupTool) string {
	switch tool {
	case penTool:
		return "pen"
	case highlighterTool:
		return "highlighter"
	case arrowTool:
		return "arrow"
	case boxTool:
		return "rect"
	case ellipseTool:
		return "ellipse"
	case mosaicTool:
		return "mosaic"
	case textTool:
		return "text"
	case cropTool:
		return "crop"
	case sampleTool:
		return "dropper"
	}
	panic("unknown markup tool: " + string(tool))
}
