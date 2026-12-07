package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// listHandle keeps the list a view made, so code outside that view can
// scroll it. A zero handle does nothing.
type listHandle struct {
	atEnd       func() bool
	scrollToEnd func()
	holdPlace   func()
	visible     func() (int, int)
	scrollTo    func(i int, align s.Alignment, a ...ui.Animation)
}

func bindList[T any, K comparable](h *listHandle, el *ui.ListElement[T, K]) *ui.ListElement[T, K] {
	if el == nil {
		*h = listHandle{}
		return el
	}
	*h = listHandle{
		atEnd:       el.AtEnd,
		scrollToEnd: el.ScrollToEnd,
		holdPlace:   el.HoldPlace,
		visible:     el.Visible,
		scrollTo:    el.ScrollTo,
	}
	return el
}

func (h listHandle) AtEnd() bool {
	if h.atEnd == nil {
		return false
	}
	return h.atEnd()
}

func (h listHandle) ScrollToEnd() {
	if h.scrollToEnd != nil {
		h.scrollToEnd()
	}
}

func (h listHandle) HoldPlace() {
	if h.holdPlace != nil {
		h.holdPlace()
	}
}

func (h listHandle) Visible() (int, int) {
	if h.visible == nil {
		return 0, -1
	}
	return h.visible()
}

func (h listHandle) ScrollTo(i int, align s.Alignment, a ...ui.Animation) {
	if h.scrollTo != nil {
		h.scrollTo(i, align, a...)
	}
}

func (h listHandle) ScrollIntoView(i int) {
	h.ScrollTo(i, 0)
}
