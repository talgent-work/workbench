package application

import (
	"context"
	"errors"
	"io"
	"mime"
	"path"
	"time"

	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

// Position is a File position as a caller names it.
type Position struct {
	Directory Named
	Name      string
}

func (p Position) position() (domain.FilePosition, error) {
	id, err := p.Directory.ID()
	if err != nil {
		return domain.FilePosition{}, err
	}
	return domain.NewFilePosition(id, p.Name)
}

// ShareLinkView is one active Share Link of a file.
type ShareLinkView struct {
	Token     string
	URL       string
	CreatedBy domain.Actor
	CreatedAt time.Time
}

// DirectoryFile is a file Storage wrote at its position with its active
// Share Links.
type DirectoryFile struct {
	StoredFile
	ShareLinks []ShareLinkView
}

// Link is an upload link or an Access Link.
type Link struct {
	URL string
	// Path is the link without the public base; only Access Links have it.
	Path      string
	ExpiresAt time.Time
}

// ContentType is the declared media type, or the one of the name's
// extension, or a generic binary type.
func (f StoredFile) ContentType() string {
	if f.Attributes.ContentType != "" {
		return f.Attributes.ContentType
	}
	if byName := mime.TypeByExtension(path.Ext(f.Position.Name)); byName != "" {
		return byName
	}
	return "application/octet-stream"
}

// ListFiles lists the files Storage wrote into a Directory with their active
// Share Links. A Directory never opened has none.
func (a *Application) ListFiles(ctx context.Context, named Named) ([]DirectoryFile, error) {
	directory, backend, err := a.readableNamed(ctx, named)
	if errors.Is(err, domain.ErrDirectoryNotOpen) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	stored, err := a.writtenFiles(ctx, backend, directory.ID)
	if err != nil {
		return nil, err
	}
	files := make([]DirectoryFile, 0, len(stored))
	for _, file := range stored {
		files = append(files, a.directoryFile(directory, file))
	}
	return files, nil
}

// DirectoryFiles answer the Directory file query: the files of the named
// Directories, and those named that were reclaimed, each as named.
type DirectoryFiles struct {
	Files     []StoredFile
	Reclaimed []Named
}

// maxDirectoryFileQuery bounds the Directories one Directory file query names.
const maxDirectoryFileQuery = 1000

// ListDirectoryFiles is the Directory file query: the files Storage wrote
// into the given Directories, Directory by Directory as given. The caller
// names only Directories whose files it authorized its reader to see; one
// never opened has none, and one reclaimed answers that it was reclaimed.
func (a *Application) ListDirectoryFiles(ctx context.Context, named []Named) (DirectoryFiles, error) {
	if len(named) > maxDirectoryFileQuery {
		return DirectoryFiles{}, ErrInvalidRequest
	}
	seen := make(map[domain.DirectoryID]bool, len(named))
	var result DirectoryFiles
	for _, each := range named {
		id, err := each.ID()
		if err != nil {
			return DirectoryFiles{}, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		_, backend, err := a.readable(ctx, id)
		if errors.Is(err, domain.ErrDirectoryNotOpen) {
			continue
		}
		if errors.Is(err, domain.ErrDirectoryReclaimed) {
			result.Reclaimed = append(result.Reclaimed, each)
			continue
		}
		if err != nil {
			return DirectoryFiles{}, err
		}
		stored, err := a.writtenFiles(ctx, backend, id)
		if err != nil {
			return DirectoryFiles{}, err
		}
		result.Files = append(result.Files, stored...)
	}
	return result, nil
}

// writtenFiles are the files of the Directory that Storage wrote: each
// records its uploader or producing Work.
func (a *Application) writtenFiles(ctx context.Context, backend DirectoryBackendPort, id domain.DirectoryID) ([]StoredFile, error) {
	stored, err := backend.List(ctx, id)
	if err != nil {
		return nil, err
	}
	written := stored[:0]
	for _, file := range stored {
		if file.Attributes.Written() {
			written = append(written, file)
		}
	}
	return written, nil
}

// IssueUpload is one intended Attachment write by a person or an Application.
type IssueUpload struct {
	Position    Position
	SpaceToken  string
	Replace     bool
	Uploader    domain.Actor
	ContentType string
}

// IssueUpload admits the write on the Space Token and returns its upload
// link. A taken name refuses a Create and a free one a Replace now; the
// commit decides again when the content arrives.
func (a *Application) IssueUpload(ctx context.Context, request IssueUpload) (Link, error) {
	writer, err := domain.AdmittedWriter(request.Uploader)
	if err != nil {
		return Link{}, err
	}
	position, err := request.Position.position()
	if err != nil {
		return Link{}, err
	}
	_, backend, err := a.admittedWrite(ctx, position.Directory, request.SpaceToken, writer)
	if err != nil {
		return Link{}, err
	}
	_, err = backend.Stat(ctx, position)
	switch {
	case err == nil && !request.Replace:
		return Link{}, ErrNameTaken
	case errors.Is(err, ErrFileNotFound) && request.Replace:
		return Link{}, ErrFileNotFound
	case err != nil && !errors.Is(err, ErrFileNotFound):
		return Link{}, err
	}
	expiresAt := a.now().UTC().Add(a.uploadTTL)
	grant := UploadGrant{Position: position, Replace: request.Replace, Uploader: writer.Actor(), ContentType: declaredContentType(request.ContentType)}
	return Link{URL: a.links.UploadURL(grant, expiresAt), ExpiresAt: expiresAt}, nil
}

// Upload writes the content an upload link admitted. It is staged completely
// before it becomes visible, so no reader sees a partial file. The uploader
// was admitted when the link was issued; the Directory must still be
// Allocated.
func (a *Application) Upload(ctx context.Context, token string, content io.Reader) (DirectoryFile, error) {
	grant, err := a.links.VerifyUpload(token, a.now())
	if err != nil {
		return DirectoryFile{}, err
	}
	writer, err := domain.AdmittedWriter(grant.Uploader)
	if err != nil {
		return DirectoryFile{}, err
	}
	directory, err := a.directories.Get(ctx, grant.Position.Directory)
	if err != nil {
		return DirectoryFile{}, err
	}
	// The signed link stands for the Space Token presented when it was
	// issued; the write is admitted again on it, so a Directory reclaimed
	// meanwhile refuses it.
	if err := directory.AdmitFileWrite(directory.SpaceToken, writer); err != nil {
		return DirectoryFile{}, err
	}
	backend, err := a.backends.of(directory)
	if err != nil {
		return DirectoryFile{}, err
	}
	stored, err := a.writeFile(ctx, backend, grant.Position, content, FileAttributes{UploaderUserID: writer.UserID(), UploaderApplicationID: writer.ApplicationID(), ContentType: grant.ContentType}, grant.Replace)
	if err != nil {
		return DirectoryFile{}, err
	}
	if err := a.fileChanged(ctx, directory.ID, grant.Position.Name, "", domain.WrittenOperation(grant.Replace), writer); err != nil {
		return DirectoryFile{}, err
	}
	return a.directoryFile(directory, stored), nil
}

// writeFile stages the content, then commits it at its position under the
// Directory's lock, following its mapped paths. A create gives the file a
// new File ID; a replace keeps the file's, and with it its Share Links.
func (a *Application) writeFile(ctx context.Context, backend DirectoryBackendPort, position domain.FilePosition, content io.Reader, attributes FileAttributes, replace bool) (StoredFile, error) {
	staged, err := backend.Stage(ctx, content, attributes)
	if err != nil {
		return StoredFile{}, err
	}
	// A committed content is no longer staged, so this removes only one that
	// was not.
	defer backend.Discard(staged)
	var stored StoredFile
	err = a.fileChange(ctx, backend, position.Directory, func(directory *domain.Directory) error {
		var commitErr error
		stored, commitErr = backend.Commit(ctx, staged, position, replace, directory.Mappings)
		return a.carriedOut(ctx, position.Directory, commitErr)
	})
	return stored, err
}

// mappedChange runs a change of the Directory's files holding its lock,
// with the Directory as it stands under the lock, so the change follows
// exactly the mapped paths it has.
func (a *Application) mappedChange(ctx context.Context, backend DirectoryBackendPort, id domain.DirectoryID, change func(*domain.Directory) error) error {
	unlock, err := backend.Lock(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	directory, err := a.directories.Get(ctx, id)
	if err != nil {
		return err
	}
	return change(directory)
}

// fileChange is a mappedChange of a file command admitted before the lock,
// admitted again under it.
func (a *Application) fileChange(ctx context.Context, backend DirectoryBackendPort, id domain.DirectoryID, change func(*domain.Directory) error) error {
	return a.mappedChange(ctx, backend, id, func(directory *domain.Directory) error {
		if err := directory.AdmitCommit(); err != nil {
			return err
		}
		return change(directory)
	})
}

// carriedOut accepts a change carried out in the Directory whose mapped
// paths fell behind: they show fewer files until the Mapped View repair
// aligns them.
func (a *Application) carriedOut(ctx context.Context, id domain.DirectoryID, err error) error {
	if errors.Is(err, ErrMappedViewBehind) {
		a.logger.WarnContext(ctx, "file change carried out; its mapped paths wait for the repair", "directory", id.Name, "error", err)
		return nil
	}
	return err
}

// RenameFile moves a file to a free name for the person or the Application
// the owner's context admitted; it keeps its File ID, so its Share Links
// follow it.
func (a *Application) RenameFile(ctx context.Context, at Position, token, newName string, actor domain.Actor) (DirectoryFile, error) {
	writer, err := domain.AdmittedWriter(actor)
	if err != nil {
		return DirectoryFile{}, err
	}
	from, err := at.position()
	if err != nil {
		return DirectoryFile{}, err
	}
	to, err := from.Renamed(newName)
	if err != nil {
		return DirectoryFile{}, err
	}
	_, backend, err := a.admittedWrite(ctx, from.Directory, token, writer)
	if err != nil {
		return DirectoryFile{}, err
	}
	var stored StoredFile
	var renamed *domain.Directory
	err = a.fileChange(ctx, backend, from.Directory, func(directory *domain.Directory) error {
		var renameErr error
		stored, renameErr = backend.Rename(ctx, from, to, directory.Mappings)
		renamed = directory
		return a.carriedOut(ctx, from.Directory, renameErr)
	})
	if err != nil {
		return DirectoryFile{}, err
	}
	if err := a.fileChanged(ctx, from.Directory, to.Name, from.Name, domain.FileRenamed, writer); err != nil {
		return DirectoryFile{}, err
	}
	return a.directoryFile(renamed, stored), nil
}

// DeleteFile deletes a file for the person or the Application the owner's
// context admitted and revokes its Share Links; deleting an absent file
// succeeds.
func (a *Application) DeleteFile(ctx context.Context, at Position, token string, actor domain.Actor) error {
	writer, err := domain.AdmittedWriter(actor)
	if err != nil {
		return err
	}
	position, err := at.position()
	if err != nil {
		return err
	}
	_, backend, err := a.admittedWrite(ctx, position.Directory, token, writer)
	if err != nil {
		return err
	}
	return a.deleteFile(ctx, backend, position, writer)
}

// deleteFile deletes the file, its links in the mapped paths first, and
// records the deletion by writer; deleting an absent file changes nothing
// and records nothing. Its Share Links stay as they are: no later file has
// its File ID, so reading through them answers that the file is gone.
func (a *Application) deleteFile(ctx context.Context, backend DirectoryBackendPort, position domain.FilePosition, writer domain.FileWriter) error {
	return a.fileChange(ctx, backend, position.Directory, func(directory *domain.Directory) error {
		removed, err := backend.Remove(ctx, position, directory.Mappings)
		if err != nil {
			return err
		}
		if !removed {
			return nil
		}
		// Recorded under the Directory's lock, so its changes are recorded
		// in the order they were carried out.
		return a.fileChanged(ctx, position.Directory, position.Name, "", domain.FileDeleted, writer)
	})
}

// admittedWrite loads the Directory and admits a write by writer on its
// token.
func (a *Application) admittedWrite(ctx context.Context, id domain.DirectoryID, token string, writer domain.FileWriter) (*domain.Directory, DirectoryBackendPort, error) {
	directory, err := a.directories.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := directory.AdmitFileWrite(token, writer); err != nil {
		return nil, nil, err
	}
	backend, err := a.backends.of(directory)
	return directory, backend, err
}

// existingFile finds an Attachment or Artifact at a position a reader names.
func (a *Application) existingFile(ctx context.Context, at Position) (*domain.Directory, DirectoryBackendPort, domain.FilePosition, error) {
	position, err := at.position()
	if err != nil {
		return nil, nil, domain.FilePosition{}, err
	}
	directory, backend, err := a.readable(ctx, position.Directory)
	if errors.Is(err, domain.ErrDirectoryNotOpen) {
		return nil, nil, domain.FilePosition{}, ErrFileNotFound
	}
	if err != nil {
		return nil, nil, domain.FilePosition{}, err
	}
	stored, err := backend.Stat(ctx, position)
	if err != nil {
		return nil, nil, domain.FilePosition{}, err
	}
	if !stored.Attributes.Written() {
		return nil, nil, domain.FilePosition{}, ErrFileNotFound
	}
	return directory, backend, position, nil
}

// declaredContentType keeps a person's declared media type only when it is
// one well-formed type; otherwise the file's name decides it when served.
func declaredContentType(declared string) string {
	mediaType, params, err := mime.ParseMediaType(declared)
	if err != nil {
		return ""
	}
	normalized := mime.FormatMediaType(mediaType, params)
	if normalized == "" || len(normalized) > maxContentTypeBytes {
		return ""
	}
	return normalized
}

// maxContentTypeBytes bounds a declared media type.
const maxContentTypeBytes = 255
