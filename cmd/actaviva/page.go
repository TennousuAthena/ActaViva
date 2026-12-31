package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
)

const pageDeadline = 12 * time.Second

// The window, its callbacks and cancellation all live on the UI thread. A
// timeout may already be queued there when the page renders or closes.
func pageTimeout(dispatch func(func()), reload, warn func()) (stop func()) {
	var timer *time.Timer
	after := func(action func()) *time.Timer {
		return time.AfterFunc(pageDeadline, func() {
			dispatch(func() {
				if timer != nil {
					action()
				}
			})
		})
	}
	timer = after(func() {
		timer = after(warn)
		reload()
	})
	return func() {
		if timer != nil {
			timer.Stop()
			timer = nil
		}
	}
}

// Only the main window has a web page. Track its first render separately
// from the subscription to navigation events in TakeNavigation.
var waitingForPage *mygo.Window
var stopPageTimeout func()

func watchPage(w *mygo.Window) {
	p := w.Page()
	var committed, dom, loaded, gone bool
	var failure int
	p.OnDidNavigate(func(string) { committed = true })
	p.OnDOMReady(func() { dom = true })
	p.OnDidFinishLoad(func() { loaded = true })
	p.OnDidFailLoad(func(e *mygo.LoadError) { failure = e.Code })
	p.OnRenderProcessGone(func(string) { gone = true })
	report := func(action string) {
		log.Printf("window: %s pid=%d committed=%t dom=%t loaded=%t failure=%d rendererGone=%t", action, os.Getpid(), committed, dom, loaded, failure, gone)
	}
	waitingForPage = w
	stop := pageTimeout(mygo.RunOnMain, func() {
		report("page not ready, retrying")
		// Reload only the web view. The native recording session keeps running
		// and the new page subscribes to it again through watchLive.
		reload := committed
		committed, dom, loaded, failure, gone = false, false, false, 0, false
		if reload {
			p.ReloadIgnoringCache()
		} else if err := p.LoadURL("/"); err != nil {
			log.Printf("window: could not start navigation: %v", err)
		}
	}, func() {
		report("page still not ready")
		go mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Type: mygo.MessageError,
			Message: tr("界面载入失败"), Detail: tr("请重新打开应用。如正在录音，请先结束并保存录音。")})
	})
	stopPageTimeout = stop
	w.OnClosed(func() {
		stop()
		if waitingForPage == w {
			waitingForPage, stopPageTimeout = nil, nil
		}
	})
}

// PageRendered acknowledges the first layout of the app and its controls.
func (Library) PageRendered(ctx context.Context) {
	w := mygo.CallerWindow(ctx)
	mygo.RunOnMain(func() {
		if w != nil && waitingForPage == w {
			stopPageTimeout()
			waitingForPage, stopPageTimeout = nil, nil
			cleanupPortableHostWebViewDir()
			log.Printf("window: page rendered pid=%d", os.Getpid())
		}
	})
}
