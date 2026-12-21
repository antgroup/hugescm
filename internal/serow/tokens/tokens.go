// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package tokens holds the app's color theme and size sheet as plain
// data, so UI layers outside package serow can share them.
package tokens

import s "github.com/egoist/mygo/style"

// Theme is the app's color tokens.
type Theme struct {
	Surface, Sunken, Sunken2, CodeBg s.Color
	TabBand                          s.Color // the file-tab shelf ink
	Floor                            s.Color // the window's mat
	BlockEdge                        s.Color // a content card's paper edge
	Ink, Muted, Faint                s.Color // primary, secondary, tertiary text
	Accent, AccentText               s.Color // brand accent, text-safe accent
	AccentBg, AccentBorder           s.Color // the accent button's plate and edge
	OnAccent                         s.Color // text on the accent plate
	Success, Deletion, DeleText      s.Color // status and diff voices
	Hairline, HairlineStrong         s.Color // dividers
	DelRowBg, AddRowBg               s.Color // diff line washes
	// the merge editor's side washes: current (ours) and incoming (theirs),
	// plus the focused conflict's stronger pair
	MergeCurrentBg, MergeIncomingBg   s.Color
	MergeCurrentHot, MergeIncomingHot s.Color

	// the diff overview's lane: its plate, the two change lanes and the
	// slider at rest, hovered and dragged
	DiffOverviewBg                                    s.Color
	DiffOverviewRemoved, DiffOverviewInserted         s.Color
	DiffOverviewSlider                                s.Color
	DiffOverviewSliderHover, DiffOverviewSliderActive s.Color

	BadgeInk, BadgeBg s.Color // the change badge's ink and fill

	StripHi, SeamInk s.Color // the chrome strip's highlight and seam

	// the diagnostics map's five family hues
	FamilyA, FamilyB, FamilyC, FamilyD, FamilyE s.Color

	Dark bool // the theme's polarity
}

// Metrics is the size sheet, in logical pixels.
type Metrics struct {
	BodySize, BodyLine float32
	MonoSize, MonoLine float32
	TitleSize          float32
	StatusText         float32 // the status bar's item names

	Rail, List float32
	SeamTop    float32 // the chrome-to-card seam

	RadiusS, RadiusM, RadiusL float32 // small, medium, large corners
	BlockRadius               float32 // the content card's corner

	ChromeEdge float32 // the gap between cards
	WindowRim  float32 // the gap at the window edge (flush)

	TabChipPad             float32 // the tab chip's leading pad
	TabMin, TabMax         float32 // the tab chip's width bounds
	TabChipH               float32 // the tab's full-height face
	TabRowH                float32 // the tab band's height
	TabAvatar              float32 // the avatar block
	TabBadge, TabBadgeText float32 // the change badge and its type
	TabClose, TabCloseHit  float32 // the close glyph and its hit box
	TabText                float32 // the tab name's type
	Strip                  float32 // the tool row's band
	TitlePad               float32 // the title's leading pad
	TabBlock               float32 // the content band's height
	CardRadius             float32 // every card's corner
	ListMin, ListMax       float32 // the list column's width bounds
	RailBtn, RailIcon      float32 // the rail's slots
	RailTile               float32 // the rail hover tile
	Icon                   float32 // the standard icon size
	CapsSize, CapsLine     float32 // the small-caps head
	InputH                 float32 // the text inputs' height
	HeadBtn                float32 // a head's ghost icon button
	HeaderH                float32 // a card head's height
	FileHeadH              float32 // the file-history head
	WordmarkSize           float32 // the welcome wordmark
	BannerPad              float32 // the reader face's outer pad
	StatusH                float32 // the status bar's band
	TermHeadH              float32 // the terminal panel's head
	TermHDefault           float32 // the terminal band's default height
	TermMin                float32 // the terminal band's floor

	Pad, SectionPad, Gap float32 // outer pad, section pad, row gap
	Mid, Small, XS       float32 // medium, small, extra-small steps
	RailPad, RailGap     float32 // the rail's rhythm
	RowH                 float32 // a list row's height
	LetterSpace          float32 // small-caps tracking
	Check                float32 // the checkbox size
	Avatar               float32 // the workspace tab's dot
	HairlineW            float32 // the hairline width
	RowMinVis            float32 // a row's subject minimum width
	TimeCol              float32 // a row's time column
	TabAnim              float32 // the tab-switch duration in ms

	SheetRadius, ControlRadius float32 // paper and control corners
	FloatRadius                float32 // popover corners
	CardHead                   float32 // a card head's height
	CardHeadLeft               float32 // a card head's leading inset
	CardHeadRight              float32 // a card head's trailing inset
	SheetInset                 float32 // paper-to-card breathing
	StatusRadius               float32 // the status card's corner

	ContentPad, ContentGap, ReadingInset float32 // content breathing

	FloatRowH, FloatCaps float32 // a float's row and section head
	CardCaps, CardMeta   float32 // a card head's title and identity
	CardGhost            float32 // a card head's ghost button

	TermGripW, TermGripH, TermGripY float32 // the terminal grip
	PrimaryH                        float32 // the commit box's button

	RefChipMax float32 // a ref chip's width ceiling
}
