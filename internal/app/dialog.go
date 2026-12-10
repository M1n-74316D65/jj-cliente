package app

import (
	"github.com/egoist/mygo"
)

// FolderPicker abstracts native folder selection so views can be tested
// headlessly in ui.NewTester without OS dialogs.
type FolderPicker interface {
	PickDirectory(parent *mygo.Window, title string) (string, error)
}

// NativeFolderPicker opens the platform native directory chooser via mygo.Dialog.
type NativeFolderPicker struct{}

// PickDirectory displays an OS directory picker attached to parent when non-nil.
func (NativeFolderPicker) PickDirectory(parent *mygo.Window, title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    parent,
		Title:     title,
		Directory: true,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", mygo.ErrCanceled
	}
	return paths[0], nil
}

// FakeFolderPicker returns a scripted directory path or error for tests.
type FakeFolderPicker struct {
	Path  string
	Err   error
	Calls int
}

// PickDirectory records the call and returns the configured Path or Err.
func (f *FakeFolderPicker) PickDirectory(_ *mygo.Window, _ string) (string, error) {
	f.Calls++
	if f.Err != nil {
		return "", f.Err
	}
	return f.Path, nil
}

// FilePicker abstracts native single-file selection so Settings and similar
// views can be tested headlessly without OS file dialogs.
type FilePicker interface {
	PickFile(parent *mygo.Window, title string) (string, error)
}

// NativeFilePicker opens the platform native file chooser via mygo.Dialog.
type NativeFilePicker struct{}

// PickFile displays an OS file picker attached to parent when non-nil.
func (NativeFilePicker) PickFile(parent *mygo.Window, title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: parent,
		Title:  title,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", mygo.ErrCanceled
	}
	return paths[0], nil
}

// FakeFilePicker returns a scripted file path or error for tests.
type FakeFilePicker struct {
	Path  string
	Err   error
	Calls int
}

// PickFile records the call and returns the configured Path or Err.
func (f *FakeFilePicker) PickFile(_ *mygo.Window, _ string) (string, error) {
	f.Calls++
	if f.Err != nil {
		return "", f.Err
	}
	return f.Path, nil
}
