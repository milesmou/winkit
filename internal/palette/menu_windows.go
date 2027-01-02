package palette

import "golang.org/x/sys/windows"

// Windows records changes without a polling goroutine. Consume them on the
// next invocation; packaged app changes are also covered by the age limit.
type menuWatch []windows.Handle

func watchMenus() menuWatch {
	var watch menuWatch
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_CommonPrograms} {
		if path, err := windows.KnownFolderPath(id, 0); err == nil {
			if h, err := windows.FindFirstChangeNotification(path, true, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME|windows.FILE_NOTIFY_CHANGE_LAST_WRITE); err == nil {
				watch = append(watch, h)
			}
		}
	}
	return watch
}

func (w menuWatch) changed() bool {
	for _, h := range w {
		if result, err := windows.WaitForSingleObject(h, 0); err != nil || result == windows.WAIT_OBJECT_0 {
			return true
		}
	}
	return false
}

func (w menuWatch) close() {
	for _, h := range w {
		_ = windows.FindCloseChangeNotification(h)
	}
}
