//go:build linux

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"

	"github.com/egoist/mygo"
)

func checkRuntimeReady() bool {
	if mygo.WebViewAvailable() {
		return true
	}
	title := tr("缺少运行库")
	msg := tr("需要 WebKitGTK 6.0 才能打开界面。请安装系统运行库后重试（Ubuntu/Debian：libwebkitgtk-6.0-4，Fedora：webkitgtk6.0，Arch：webkitgtk-6.0）。")
	log.Printf("runtime: %s", msg)
	fmt.Fprintln(os.Stderr, msg)
	mygo.Dialog.Error(title, msg)
	return false
}

func formatLinuxRunError(err error) (string, string) {
	text := err.Error()
	if strings.Contains(text, "libgtk-4") || strings.Contains(text, "GTK 4.14") {
		return tr("缺少运行库"), tr("需要 GTK 4.14 或更高版本才能打开界面。请安装系统运行库后重试（Ubuntu/Debian：libgtk-4-1，Fedora/Arch：gtk4）。") + "\n\n" + text
	}
	return tr("无法打开界面"), text
}

func reportRunError(err error) {
	title, msg := formatLinuxRunError(err)
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		showLinuxFallbackAlert(title, msg)
	}
	os.Exit(1)
}

func showLinuxFallbackAlert(title, msg string) {
	for _, candidate := range [][]string{
		{"zenity", "--error", "--title=" + title, "--text=" + msg},
		{"kdialog", "--error", msg, "--title", title},
		{"xmessage", "-center", title + "\n\n" + msg},
	} {
		if path, err := exec.LookPath(candidate[0]); err == nil {
			_ = exec.Command(path, candidate[1:]...).Run()
			return
		}
	}
}
