// Command skein is the cross-platform 120fps native desktop UI for skein,
// built exclusively on MyGo Native UI (Direct3D 11 / Metal / OpenGL, CGO_ENABLED=0,
// zero Electron, zero WebView).
package main

import (
	"flag"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/apps/desktop/locales"
)

func main() {
	var (
		autoCloseMs = flag.Int("autoclose-ms", 0, "automatically close window after N ms (for smoke/frame-stats runs)")
		initLocale  = flag.String("locale", "", "initial locale override (en-US or zh-CN)")
	)
	flag.Parse()

	app := gui.New(gui.Options{
		InitialLocale: *initLocale,
	})

	mygo.App.WhenReady(func() {
		if *initLocale != "" {
			mygo.App.SetLocale(*initLocale)
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     locales.AppTitle(),
			Width:     1380,
			Height:    860,
			MinWidth:  920,
			MinHeight: 580,
			Content:   ui.View(app.View),
		})
		app.BindWindow(win)
		mygo.App.OnLocaleChanged(func(string) {
			win.SetTitle(locales.AppTitle())
		})
		win.OnClosed(func() {
			app.Close()
		})

		if *autoCloseMs > 0 {
			go func() {
				time.Sleep(time.Duration(*autoCloseMs) * time.Millisecond)
				win.Close()
			}()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
