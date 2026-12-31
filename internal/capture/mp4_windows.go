package capture

import (
	"errors"
	"fmt"
	"image"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Media Foundation sink writer. All COM objects stay on the recording thread.
var (
	mf           = windows.NewLazySystemDLL("mfplat.dll")
	readWrite    = windows.NewLazySystemDLL("mfreadwrite.dll")
	createWriter = readWrite.NewProc("MFCreateSinkWriterFromURL")
	createMedia  = mf.NewProc("MFCreateMediaType")
	createSample = mf.NewProc("MFCreateSample")
	createBuffer = mf.NewProc("MFCreateMemoryBuffer")
	mfStart      = mf.NewProc("MFStartup")
	mfStop       = mf.NewProc("MFShutdown")
)

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return g
}

// mfapi.h media types and attributes.
var (
	majorType = guid("48eba18e-f8c9-4687-bf11-0a74c9f96a8f")
	subtype   = guid("f7e34c9a-42e8-4714-b74b-cb29d72c35e5")
	frameSize = guid("1652c33d-d6b2-4012-b834-72030849a37d")
	frameRate = guid("c459a2e8-3d2c-4e44-b132-fee5156c7bb0")
	aspect    = guid("c6376a1e-8d0a-4027-be45-6d9a0ad39bb6")
	interlace = guid("e2724bb8-e676-4806-b4b2-a8d6efb44ccd")
	bitrate   = guid("20332624-fb0d-4d9e-bd0d-cbf6786c102e")
	video     = guid("73646976-0000-0010-8000-00aa00389b71")
	h264      = guid("34363248-0000-0010-8000-00aa00389b71")
	rgb32     = guid("00000016-0000-0010-8000-00aa00389b71")
)

type comObject struct{ table *[44]uintptr }

func checkHR(hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("系统视频编码失败 (0x%08X)", uint32(hr))
	}
	return nil
}

//go:uintptrescapes
func (obj *comObject) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(obj.table[method], append([]uintptr{uintptr(unsafe.Pointer(obj))}, args...)...)
	return checkHR(hr)
}

func (obj *comObject) release() { obj.call(2) }

func mediaType(w, h, fps int, format *windows.GUID) (*comObject, error) {
	var mt *comObject
	hr, _, _ := createMedia.Call(uintptr(unsafe.Pointer(&mt)))
	if err := checkHR(hr); err != nil {
		return nil, err
	}
	// IMFAttributes::SetUINT32, SetUINT64 and SetGUID.
	const set32, set64, setGUID = 21, 22, 24
	for _, prop := range []struct {
		method int
		key    *windows.GUID
		value  uintptr
	}{
		{setGUID, &majorType, uintptr(unsafe.Pointer(&video))},
		{setGUID, &subtype, uintptr(unsafe.Pointer(format))},
		{set32, &interlace, 2}, // progressive
		{set64, &frameSize, uintptr(w)<<32 | uintptr(h)},
		{set64, &frameRate, uintptr(fps)<<32 | 1},
		{set64, &aspect, 1<<32 | 1},
		{set32, &bitrate, uintptr(min(24000000, max(1000000, w*h*4)))},
	} {
		if prop.key == &bitrate && format != &h264 {
			continue
		}
		if err := mt.call(prop.method, uintptr(unsafe.Pointer(prop.key)), prop.value); err != nil {
			mt.release()
			return nil, err
		}
	}
	return mt, nil
}

type mp4Writer struct {
	writer *comObject
	stream uint32
}

func newMP4(path string, w, h, fps int) (*mp4Writer, error) {
	if createWriter.Find() != nil || mfStart.Find() != nil {
		return nil, errors.New("系统缺少媒体功能包，无法录制 MP4")
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && err != syscall.Errno(1) {
		return nil, err
	}
	hr, _, _ := mfStart.Call(0x20070, 1)
	if err := checkHR(hr); err != nil {
		windows.CoUninitialize()
		return nil, err
	}
	out := &mp4Writer{}
	if err := out.init(path, w, h, fps); err != nil {
		out.close()
		return nil, err
	}
	return out, nil
}

func (m *mp4Writer) init(path string, w, h, fps int) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	hr, _, _ := createWriter.Call(uintptr(unsafe.Pointer(name)), 0, 0, uintptr(unsafe.Pointer(&m.writer)))
	if err := checkHR(hr); err != nil {
		return err
	}
	output, err := mediaType(w, h, fps, &h264)
	if err != nil {
		return err
	}
	defer output.release()
	input, err := mediaType(w, h, fps, &rgb32)
	if err != nil {
		return err
	}
	defer input.release()
	// IMFSinkWriter::AddStream, SetInputMediaType, BeginWriting.
	if err = m.writer.call(3, uintptr(unsafe.Pointer(output)), uintptr(unsafe.Pointer(&m.stream))); err != nil {
		return err
	}
	if err = m.writer.call(4, uintptr(m.stream), uintptr(unsafe.Pointer(input)), 0); err != nil {
		return err
	}
	return m.writer.call(5)
}

func (m *mp4Writer) write(img *image.RGBA, start, duration time.Duration) error {
	var buf, sample *comObject
	n := uintptr(len(img.Pix))
	hr, _, _ := createBuffer.Call(n, uintptr(unsafe.Pointer(&buf)))
	if err := checkHR(hr); err != nil {
		return err
	}
	defer buf.release()
	var p *byte
	if err := buf.call(3, uintptr(unsafe.Pointer(&p)), 0, 0); err != nil {
		return err
	}
	// RGB32 is bottom-up BGRX. The source is top-down RGBA.
	dst := unsafe.Slice(p, n)
	for y := 0; y < img.Rect.Dy(); y++ {
		src := img.Pix[y*img.Stride:][:img.Stride]
		row := dst[(img.Rect.Dy()-y-1)*img.Stride:][:img.Stride]
		for x := 0; x < len(src); x += 4 {
			row[x], row[x+1], row[x+2], row[x+3] = src[x+2], src[x+1], src[x], 255
		}
	}
	if err := buf.call(4); err != nil {
		return err
	} // Unlock
	if err := buf.call(6, n); err != nil {
		return err
	} // SetCurrentLength
	hr, _, _ = createSample.Call(uintptr(unsafe.Pointer(&sample)))
	if err := checkHR(hr); err != nil {
		return err
	}
	defer sample.release()
	// IMFSample::AddBuffer, SetSampleTime and SetSampleDuration (100ns).
	if err := sample.call(42, uintptr(unsafe.Pointer(buf))); err != nil {
		return err
	}
	if err := sample.call(36, uintptr(start/100)); err != nil {
		return err
	}
	if err := sample.call(38, uintptr(duration/100)); err != nil {
		return err
	}
	return m.writer.call(6, uintptr(m.stream), uintptr(unsafe.Pointer(sample)))
}

func (m *mp4Writer) close() error {
	var err error
	if m.writer != nil {
		err = m.writer.call(11) // IMFSinkWriter::Finalize
		m.writer.release()
	}
	mfStop.Call()
	windows.CoUninitialize()
	return err
}
