//go:build windows

package main

import (
	"net"
	"os"
	"time"
)

// newCameraFrameSource picks the capture backend. TRYOMARCHY_FAKE_CAMERA makes
// the bridge emit a moving test pattern instead of touching hardware, so the
// guest half can be exercised end to end without a camera.
func newCameraFrameSource() cameraFrameSource {
	if os.Getenv("TRYOMARCHY_FAKE_CAMERA") != "" {
		logf("camera: using the synthetic frame source")
		return &syntheticCameraSource{}
	}
	return &mfCameraSource{}
}

// runCameraBridge listens for QEMU's camera chardev and serves the guest
// protocol on it. The camera is optional: when its port cannot be opened
// Omarchy still starts, without a camera for this session.
func runCameraBridge(preferences desktopPreferences) {
	if preferences.CameraDisabled {
		cameraState.Store(uiText("camera.off"))
	}
	listener, err := net.Listen("tcp", qemuBridgeAddress(cameraPort))
	if err != nil {
		message := uiTextWith("tray.port.camera", map[string]string{"reason": optionalPortReason(cameraPort, err)})
		logf("camera: %s (%v)", message, err)
		cameraState.Store(message)
		showTrayNotice(uiText("tray.port.title"), message)
		return
	}
	logf("camera: bridge listening on %s", listener.Addr())
	// Only this launcher's QEMU chardev may receive frames; see
	// serveQEMUBridge.
	go acceptQEMUBridge(listener, "camera", func(conn net.Conn) {
		if err := serveCamera(conn, configuredCameraSource(preferences)); err != nil {
			logf("camera: %v", err)
		}
	})
}

// syntheticCameraSource emits a slow-moving bar as video-range NV12. It exists
// only for testing the bridge without hardware.
type syntheticCameraSource struct {
	frames chan []byte
	stopCh chan struct{}
}

func (s *syntheticCameraSource) start() (<-chan []byte, error) {
	s.frames = make(chan []byte, 2)
	s.stopCh = make(chan struct{})
	stopCh, frames := s.stopCh, s.frames
	go func() {
		ticker := time.NewTicker(time.Second / 30)
		defer ticker.Stop()
		var column int
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				select {
				case frames <- syntheticFrame(column):
				default: // drop when the reader is behind
				}
				column = (column + 8) % cameraWidth
			}
		}
	}()
	return s.frames, nil
}

func (s *syntheticCameraSource) stop() {
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
}

func syntheticFrame(column int) []byte {
	frame := cameraBlackFrame()
	luma := cameraWidth * cameraHeight
	for y := 0; y < cameraHeight; y++ {
		for x := 0; x < 64; x++ {
			px := (column + x) % cameraWidth
			frame[y*cameraWidth+px] = 180
		}
	}
	for i := luma; i < cameraFrameBytes; i++ {
		frame[i] = 96
	}
	return frame
}

func configuredCameraSource(p desktopPreferences) cameraFrameSource {
	if p.CameraDisabled {
		return disabledCameraSource{}
	}
	if os.Getenv("TRYOMARCHY_FAKE_CAMERA") != "" {
		return newCameraFrameSource()
	}
	return &mfCameraSource{deviceID: p.CameraID}
}
