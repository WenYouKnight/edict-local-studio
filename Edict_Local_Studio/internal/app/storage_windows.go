package app

import (
	"context"
	"errors"
	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func InstallDataDir(install string) (string, error) {
	volume := filepath.VolumeName(install)
	if !filepath.IsAbs(install) || len(volume) != 2 || strings.EqualFold(volume, "C:") {
		return "", errors.New("请将 Edict 安装到 C 盘以外的本地磁盘")
	}
	return filepath.Join(install, "data"), nil
}

func PrepareStorage(data, legacy string) error {
	for _, name := range []string{"", "temp", "webview", "exports", "backups", "restores"} {
		path := filepath.Join(data, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		if !strings.EqualFold(filepath.VolumeName(resolved), filepath.VolumeName(data)) {
			return errors.New("数据目录被重定向至其他磁盘：" + path)
		}
		probe, err := os.CreateTemp(path, "write-check-")
		if err != nil {
			return err
		}
		if err := probe.Close(); err != nil {
			return err
		}
		if err := os.Remove(probe.Name()); err != nil {
			return err
		}
	}
	for _, name := range []string{"edict.db", "data-location"} {
		if _, err := os.Stat(filepath.Join(data, name)); !os.IsNotExist(err) {
			return err
		}
	}
	if legacy == "" {
		return nil
	}
	source := legacy
	location, err := os.ReadFile(filepath.Join(legacy, "data-location"))
	if err == nil {
		source = string(location)
		if !filepath.IsAbs(source) || len(filepath.VolumeName(source)) != 2 {
			return errors.New("旧数据库位置无效，请检查旧版 data-location")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	db := filepath.Join(source, "edict.db")
	if _, err := os.Stat(db); os.IsNotExist(err) && source == legacy {
		return nil
	} else if err != nil {
		return err
	}
	// Refuse a live SQLite database. Keep the old files untouched.
	ptr, err := windows.UTF16PtrFromString(db)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(ptr, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return errors.New("请先关闭旧版，再重试读取 " + db + "：" + err.Error())
	}
	input := os.NewFile(uintptr(h), db)
	defer input.Close()
	for _, suffix := range []string{"-wal", "-journal"} {
		if info, err := os.Stat(db + suffix); err == nil && info.Size() > 0 {
			return errors.New("旧数据库有未合并事务，请用旧版正常打开并关闭后重试")
		} else if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	stage, err := os.MkdirTemp(data, "upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	target := filepath.Join(stage, "edict.db")
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, input)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n == 0 {
		return errors.New("旧数据库为空，已停止迁移")
	}
	snapshot, err := store.Open(target)
	if err != nil {
		return err
	}
	err = snapshot.Health(context.Background())
	closeErr = snapshot.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	for provider := range endpoints {
		name := provider + ".dpapi"
		raw, err := os.ReadFile(filepath.Join(legacy, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(stage, name), raw, 0600); err != nil {
			return err
		}
		if err = publishFile(stage, data, name); err != nil && !os.IsExist(err) {
			return err
		}
	}
	return publishFile(stage, data, "edict.db")
}

// MoveFile fails if another startup already populated the destination.
func publishFile(stage, data, name string) error {
	return windows.MoveFile(windows.StringToUTF16Ptr(filepath.Join(stage, name)), windows.StringToUTF16Ptr(filepath.Join(data, name)))
}
