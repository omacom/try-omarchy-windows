//go:build windows

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
)

func runClipboardBridge() {
	cache, err := clipboardFilesCache()
	if err != nil {
		fatal(uiTextWith("fatal.file_transfers", map[string]string{"error": err.Error()}))
	}
	if err := validateMovePath(cache); err != nil {
		fatal(uiTextWith("fatal.file_transfers", map[string]string{"error": err.Error()}))
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		fatal(uiTextWith("fatal.file_transfers", map[string]string{"error": err.Error()}))
	}
	streamingCache := filepath.Join(cache, "streaming")
	if err := validateMovePath(streamingCache); err != nil {
		fatal(uiTextWith("fatal.file_transfers", map[string]string{"error": err.Error()}))
	}
	if err := os.MkdirAll(streamingCache, 0700); err != nil {
		fatal(uiTextWith("fatal.file_transfers", map[string]string{"error": err.Error()}))
	}
	transfers := newFileTransferService(streamingCache, clipboardTransferLimits)
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", transferPort))
	if err != nil {
		fatal(portBindMessage(transferPort, err))
	}
	go func() {
		if err := transfers.Serve(listener); err != nil {
			logf("file transfers: %v", err)
		}
	}()
	b := &clipBridge{dropRequests: make(chan droppedFiles, 8), setDropPaths: func(paths []string) bool { go runFileDropWindow(paths, false); return true }, transferError: reportTransferError, showTransfer: showTransferProgress, transfers: transfers, getPaths: clipboardGetFilePaths, setPaths: clipboardSetFilePaths, getHost: clipboardGetItem, setHost: clipboardSetItem, sequence: clipboardSequence, sessionStarted: desktopSessionStarted}
	b.authorizePeer = connectionFromQEMU
	b.readPaths = clipboardReadFilePaths
	b.readHost = clipboardReadNonFileItem
	b.hostShareable = clipboardHostShareable
	// The lifecycle port already made this the only running launcher, so a
	// failure here is another program or a port Windows has reserved. Say
	// that now instead of leaving the desktop without a clipboard.
	push, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", clipPushPort))
	if err != nil {
		fatal(portBindMessage(clipPushPort, err))
	}
	pull, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", clipPullPort))
	if err != nil {
		fatal(portBindMessage(clipPullPort, err))
	}
	for _, dir := range []string{cache, transfers.cache} {
		if err := cleanClipboardTransferOrphans(dir); err != nil {
			logf("clipboard cache: %v", err)
		}
	}
	logf("clipboard: guest->host on %d, host->guest on %d", clipPushPort, clipPullPort)

	desktopClipboard.Store(b)
	go func() {
		for dropped := range b.dropRequests {
			if err := b.offerDroppedFiles(dropped); err != nil {
				b.transferError(err)
			}
		}
	}()
	go b.acceptPush(push)
	go b.acceptPull(pull)
	go b.pollHost()
}
