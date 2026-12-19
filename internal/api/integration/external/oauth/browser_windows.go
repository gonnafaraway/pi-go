package oauth

import "golang.org/x/sys/windows"

func launch(link string) error {
	path, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, path, nil, nil, windows.SW_SHOWNORMAL)
}
