package workbenchdesktop

import (
	"github.com/egoist/mygo"
)

type nativeDialogs struct{}

func jsonFilters() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}
}

func (nativeDialogs) OpenWorkspace() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "打开工作区",
		Filters: jsonFilters(),
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (nativeDialogs) SaveWorkspace(defaultPath string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "保存工作区",
		DefaultPath: defaultPath,
		Filters:     jsonFilters(),
	})
}

func (nativeDialogs) ExportLoad(defaultPath string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出压测报告",
		DefaultPath: defaultPath,
		Filters:     jsonFilters(),
	})
}
