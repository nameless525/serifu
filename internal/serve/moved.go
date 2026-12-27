package serve

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"serifu/internal/downloads"
	"serifu/internal/fsx"
)

// folderFile says where the videos were when Serifu last ran.
const folderFile = "folder"

// follow puts right what the library says about where the videos are. A phone may give an app another
// folder with every update, and takes what is in it along.
func follow(state, now string) error {
	if err := os.MkdirAll(state, 0o700); err != nil {
		return err
	}
	path := filepath.Join(state, folderFile)
	was, err := os.ReadFile(path)
	if string(was) == now {
		return nil
	}
	if err == nil && len(was) > 0 {
		for _, name := range []string{"settings.json", downloads.List} {
			if err := renamed(filepath.Join(state, name), string(was), now); err != nil {
				return err
			}
		}
	}
	return fsx.WriteAtomic(path, []byte(now), 0o600)
}

// renamed replaces the start of every path in a file of ours. One that can't be read is left for whoever
// it belongs to.
func renamed(file, from, to string) error {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	if data, err = json.Marshal(replaced(v, from, to)); err != nil {
		return err
	}
	return fsx.WriteAtomic(file, data, 0o600)
}

func replaced(v any, from, to string) any {
	switch v := v.(type) {
	case string:
		if rest, ok := strings.CutPrefix(v, from); ok && (rest == "" || rest[0] == filepath.Separator) {
			return to + rest
		}
	case []any:
		for i := range v {
			v[i] = replaced(v[i], from, to)
		}
	case map[string]any:
		for k := range v {
			v[k] = replaced(v[k], from, to)
		}
	}
	return v
}
