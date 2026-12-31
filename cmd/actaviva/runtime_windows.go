//go:build windows

package main

import (
	"fmt"
	"log"
	"os"

	"github.com/egoist/mygo"
)

const webView2DownloadURL = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

func checkRuntimeReady() bool {
	if mygo.WebViewAvailable() {
		return true
	}
	title := tr("缺少 WebView2 运行时")
	msg := tr("需要安装 Microsoft Edge WebView2 运行时才能打开界面。安装完成后请重新打开「记得」。")
	log.Printf("runtime: %s (%s)", msg, webView2DownloadURL)
	fmt.Fprintf(os.Stderr, "%s: %s\n%s\n", title, msg, webView2DownloadURL)
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:          mygo.MessageError,
		Title:         title,
		Message:       msg,
		Detail:        webView2DownloadURL,
		Buttons:       []string{tr("下载 WebView2"), tr("关闭")},
		DefaultButton: 0,
		CancelButton:  1,
	})
	if err == nil && res.Button == 0 {
		_ = mygo.Shell.OpenExternal(webView2DownloadURL)
	}
	return false
}

func reportRunError(err error) { log.Fatal(err) }
