package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"

	"github.com/riseagain-digital/rotaseer/internal/crypt"
)

// Environment variables read by the file commands.
const (
	envKeyFile    = "ROTASEER_AGE_KEY_FILE"
	envRecipients = "ROTASEER_AGE_RECIPIENTS"
)

const keygenHelp = `Usage: rotaseer keygen [-o file]

Creates an age X25519 identity. With -o the identity is written to a new
file with mode 0600 and only the public recipient is printed. Without -o the
identity is printed and the recipient goes to stderr.
`

func runKeygen(_ context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "keygen", keygenHelp)
	out := fs.String("o", "", "write the identity to this `file`")
	pos, code, ok := fs.parse(args)
	if !ok {
		return code
	}
	if len(pos) != 0 {
		return fs.usageError("unexpected argument %q", pos[0])
	}
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return e.errorf("keygen: %v", err)
	}
	recipient := id.Recipient().String()
	content := fmt.Sprintf("# created: %s\n# public key: %s\n%s\n", time.Now().UTC().Format(time.RFC3339), recipient, id.String())
	if *out == "" {
		fmt.Fprint(e.stdout, content)
		fmt.Fprintf(e.stderr, "Public key: %s\n", recipient)
		return exitOK
	}
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return e.errorf("keygen: %v", err)
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return e.errorf("keygen: %v", err)
	}
	if err := f.Close(); err != nil {
		return e.errorf("keygen: %v", err)
	}
	fmt.Fprintln(e.stdout, recipient)
	return exitOK
}

const encryptHelp = `Usage: rotaseer encrypt -r <recipient> [-r <recipient>...] [--in-place] <file>

Encrypts every value of a YAML, JSON or dotenv file. Keys and structure stay
readable. The result goes to stdout, or back to the file with --in-place.
Recipients can also come from ROTASEER_AGE_RECIPIENTS, separated by commas.
Use - as the file to read stdin, together with --input-type.
`

func runEncrypt(_ context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "encrypt", encryptHelp)
	var recipients listFlag
	fs.Var(&recipients, "r", "age `recipient` to encrypt to, repeat for more")
	inPlace := fs.Bool("in-place", false, "write the result back to the file")
	inputType := fs.String("input-type", "", "file format: yaml, json or dotenv (default from the file name)")
	regex := fs.String("encrypted-regex", "", "only encrypt values under keys that match this `regex`")
	pos, code, ok := fs.parse(args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		return fs.usageError("expected one file")
	}
	if len(recipients) == 0 {
		_ = recipients.Set(os.Getenv(envRecipients))
	}
	if len(recipients) == 0 {
		return fs.usageError("no recipient, pass -r or set %s", envRecipients)
	}
	path := pos[0]
	if path == "-" && *inPlace {
		return fs.usageError("--in-place needs a file")
	}
	format, err := fileFormat(path, *inputType)
	if err != nil {
		return e.errorf("encrypt: %v", err)
	}
	data, err := readInput(path)
	if err != nil {
		return e.errorf("encrypt: %v", err)
	}
	out, err := crypt.Encrypt(data, format, crypt.EncryptOptions{Recipients: recipients, EncryptedRegex: *regex})
	if err != nil {
		return e.errorf("encrypt %s: %v", path, err)
	}
	if *inPlace {
		if err := writeAtomic(path, out); err != nil {
			return e.errorf("encrypt: %v", err)
		}
		return exitOK
	}
	_, _ = e.stdout.Write(out)
	return exitOK
}

const decryptHelp = `Usage: rotaseer decrypt [-i identity] <file>

Checks and decrypts a file and prints it to stdout. It never writes the
plaintext to disk. The identity file comes from -i or ROTASEER_AGE_KEY_FILE.
`

func runDecrypt(_ context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "decrypt", decryptHelp)
	var idFiles listFlag
	fs.Var(&idFiles, "i", "age identity `file`, repeat for more")
	inputType := fs.String("input-type", "", "file format: yaml, json or dotenv (default from the file name)")
	pos, code, ok := fs.parse(args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		return fs.usageError("expected one file")
	}
	path := pos[0]
	format, err := fileFormat(path, *inputType)
	if err != nil {
		return e.errorf("decrypt: %v", err)
	}
	ids, err := loadIdentities(idFiles)
	if err != nil {
		return e.errorf("decrypt: %v", err)
	}
	data, err := readInput(path)
	if err != nil {
		return e.errorf("decrypt: %v", err)
	}
	out, _, err := crypt.Decrypt(data, format, ids)
	if err != nil {
		return e.errorf("decrypt %s: %v", path, err)
	}
	_, _ = e.stdout.Write(out)
	return exitOK
}

const editHelp = `Usage: rotaseer edit [-i identity] <file>

Decrypts a file into a private temporary file, opens it in $EDITOR, and
encrypts it again for the same recipients. The temporary file has mode 0600,
is overwritten with zeros and removed when the editor closes. Nothing is
written when the content did not change.
`

func runEdit(ctx context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "edit", editHelp)
	var idFiles listFlag
	fs.Var(&idFiles, "i", "age identity `file`, repeat for more")
	inputType := fs.String("input-type", "", "file format: yaml, json or dotenv (default from the file name)")
	pos, code, ok := fs.parse(args)
	if !ok {
		return code
	}
	if len(pos) != 1 || pos[0] == "-" {
		return fs.usageError("expected one file")
	}
	path := pos[0]
	format, err := fileFormat(path, *inputType)
	if err != nil {
		return e.errorf("edit: %v", err)
	}
	ids, err := loadIdentities(idFiles)
	if err != nil {
		return e.errorf("edit: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return e.errorf("edit: %v", err)
	}
	plain, meta, err := crypt.Decrypt(data, format, ids)
	if err != nil {
		return e.errorf("edit %s: %v", path, err)
	}
	tmp, err := newTempFile(path, plain)
	wipeBytes(plain)
	if err != nil {
		return e.errorf("edit: %v", err)
	}
	defer tmp.wipe()

	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	before, err := os.ReadFile(tmp.path)
	if err != nil {
		return e.errorf("edit: %v", err)
	}
	defer wipeBytes(before)
	for {
		if err := runEditor(ctx, e, editor, tmp.path); err != nil {
			return e.errorf("edit: %v, the file was not changed", err)
		}
		if ctx.Err() != nil {
			return e.errorf("edit: canceled, the file was not changed")
		}
		edited, err := os.ReadFile(tmp.path)
		if err != nil {
			return e.errorf("edit: %v", err)
		}
		if bytes.Equal(edited, before) {
			wipeBytes(edited)
			fmt.Fprintln(e.stderr, "No changes, the file was not written.")
			return exitOK
		}
		out, err := crypt.Encrypt(edited, format, crypt.EncryptOptions{Recipients: meta.RecipientNames(), EncryptedRegex: meta.EncryptedRegex})
		wipeBytes(edited)
		if err != nil {
			fmt.Fprintf(e.stderr, "rotaseer: edit: %v\nPress Enter to edit again, or Ctrl-D to cancel.\n", err)
			if _, err := bufio.NewReader(Stdin).ReadString('\n'); err != nil {
				return e.errorf("edit: canceled, the file was not changed")
			}
			continue
		}
		if err := writeAtomic(path, out); err != nil {
			return e.errorf("edit: %v", err)
		}
		return exitOK
	}
}

// runEditor runs the editor through the shell so that EDITOR can hold flags,
// such as "code --wait". A terminate signal stops the editor so the
// temporary file is still wiped.
func runEditor(ctx context.Context, e *env, editor, path string) error {
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = e.stdout
	cmd.Stderr = e.stderr
	if f, ok := e.stdout.(*os.File); ok {
		cmd.Stdout = f
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start editor: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("editor failed: %w", err)
			}
			return nil
		case s := <-signals:
			// The editor gets Ctrl-C itself. Other signals end the edit.
			if s != os.Interrupt {
				_ = cmd.Process.Kill()
			}
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-done
			return errors.New("canceled")
		}
	}
}

type tempFile struct {
	dir, path string
}

func newTempFile(original string, content []byte) (*tempFile, error) {
	dir, err := os.MkdirTemp("", "rotaseer-edit-")
	if err != nil {
		return nil, err
	}
	t := &tempFile{dir: dir, path: filepath.Join(dir, filepath.Base(original))}
	f, err := os.OpenFile(t.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	_, werr := f.Write(content)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		t.wipe()
		return nil, err
	}
	return t, nil
}

// wipe overwrites the file with zeros before it removes it. Editors can keep
// their own swap or backup files, which this cannot reach.
func (t *tempFile) wipe() {
	if info, err := os.Stat(t.path); err == nil {
		if f, err := os.OpenFile(t.path, os.O_WRONLY, 0); err == nil {
			_, _ = f.Write(make([]byte, info.Size()))
			_ = f.Sync()
			_ = f.Close()
		}
	}
	_ = os.RemoveAll(t.dir)
}

func wipeBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func fileFormat(path, inputType string) (crypt.Format, error) {
	if inputType != "" {
		return crypt.ParseFormat(inputType)
	}
	if path == "-" {
		return crypt.FormatUnknown, errors.New("set --input-type when reading stdin")
	}
	return crypt.FormatFromPath(path)
}

func readInput(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(Stdin)
	}
	return os.ReadFile(path)
}

func loadIdentities(files []string) ([]age.Identity, error) {
	if len(files) == 0 {
		if f := os.Getenv(envKeyFile); f != "" {
			files = []string{f}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no identity, pass -i or set %s", envKeyFile)
	}
	var ids []age.Identity
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		parsed, err := crypt.ParseIdentities(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		ids = append(ids, parsed...)
	}
	return ids, nil
}

// writeAtomic replaces path with data and keeps the file mode.
func writeAtomic(path string, data []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+strings.TrimPrefix(filepath.Base(path), ".")+".rotaseer-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr, os.Chmod(tmp, mode)); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
