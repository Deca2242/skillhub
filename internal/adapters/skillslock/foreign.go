package skillslock

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/orderedjson"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

const (
	// MaxForeignBytes bounds the size of a foreign lock read from disk.
	MaxForeignBytes int64 = 1 << 20 // 1 MiB
	// MaxForeignEntries bounds the number of entries in a foreign lock.
	MaxForeignEntries = 200
)

// The refusals of ReadForeign, which ports documents.
var (
	ErrForeignNotRegular     = ports.ErrForeignLockNotRegular
	ErrForeignTooLarge       = ports.ErrForeignLockTooLarge
	ErrForeignVersion        = ports.ErrForeignLockVersion
	ErrForeignTooManyEntries = ports.ErrForeignLockTooManyEntries
	ErrForeignDuplicateKey   = ports.ErrForeignLockDuplicateKey
	ErrForeignMalformed      = ports.ErrForeignLockMalformed
)

// ReadForeign reads and validates an untrusted global skills lock from path
// using files. A symlink is resolved through the same linkResolver Store uses;
// the final read goes through files.ReadRegularFile so FIFOs, sockets,
// devices and directories fail without blocking and MaxForeignBytes is
// enforced while reading. It requires version 3 exactly, rejects duplicate
// JSON keys, and enforces MaxForeignEntries.
func ReadForeign(files ports.FileOps, path string) (domain.SkillsLock, error) {
	target, err := resolveForeignPath(files, path)
	if err != nil {
		return domain.SkillsLock{}, err
	}
	data, err := files.ReadRegularFile(target, MaxForeignBytes)
	if err != nil {
		switch {
		case errors.Is(err, ports.ErrNotRegular):
			return domain.SkillsLock{}, fmt.Errorf("%w: %w", ErrForeignNotRegular, err)
		case errors.Is(err, ports.ErrFileTooLarge):
			return domain.SkillsLock{}, fmt.Errorf("%w: %w", ErrForeignTooLarge, err)
		default:
			return domain.SkillsLock{}, err
		}
	}
	return parseForeign(data)
}

func resolveForeignPath(files ports.FileOps, path string) (string, error) {
	mode, err := files.Mode(path)
	if err != nil {
		return "", err
	}
	if mode&fs.ModeSymlink == 0 {
		return path, nil
	}
	links, ok := files.(linkResolver)
	if !ok {
		return "", fmt.Errorf("%w: %T cannot follow symlink", ErrForeignNotRegular, files)
	}
	target, err := links.ResolveLink(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
			return "", err
		}
		return "", fmt.Errorf("%w: %s: %w", ErrForeignNotRegular, path, err)
	}
	return target, nil
}

func parseForeign(data []byte) (domain.SkillsLock, error) {
	p, err := parse(data)
	if err != nil {
		if errors.Is(err, orderedjson.ErrDuplicateKey) {
			return domain.SkillsLock{}, fmt.Errorf("%w: %w", ErrForeignDuplicateKey, err)
		}
		return domain.SkillsLock{}, fmt.Errorf("%w: %w", ErrForeignMalformed, err)
	}
	if err := checkVersion(p.doc.Root()); err != nil {
		return domain.SkillsLock{}, fmt.Errorf("%w: %w", ErrForeignVersion, err)
	}
	if len(p.entries) > MaxForeignEntries {
		return domain.SkillsLock{}, fmt.Errorf("%w: %d > %d", ErrForeignTooManyEntries, len(p.entries), MaxForeignEntries)
	}
	return domain.SkillsLock{
		Version:  supportedVersion,
		Entries:  p.entries,
		Revision: revision(data),
	}, nil
}
