package console

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

type LineInput interface {
	ReadLine(prompt string, out io.Writer) (string, error)
}

func NewLineInput(reader *bufio.Reader, file *os.File, stdinIsTerminal bool) LineInput {
	if reader == nil {
		reader = bufio.NewReader(strings.NewReader(""))
	}
	if stdinIsTerminal && file != nil {
		return &ttyLineInput{reader: reader, file: file}
	}
	return &bufferedLineInput{reader: reader}
}

func NewBufferedLineInput(reader *bufio.Reader) LineInput {
	if reader == nil {
		reader = bufio.NewReader(strings.NewReader(""))
	}
	return &bufferedLineInput{reader: reader}
}

type SharedLineInput struct {
	reader          *bufio.Reader
	lineInput       LineInput
	file            *os.File
	stdinIsTerminal bool
	lease           chan struct{}
	ready           func(*os.File) bool
}

// SharedLineInput serializes all terminal reads so the main prompt, approval
// prompts, and choice prompts do not compete for stdin while still allowing the
// interactive loop to opportunistically poll for foreground commands.
func NewSharedLineInput(reader *bufio.Reader, file *os.File, stdinIsTerminal bool) *SharedLineInput {
	lease := make(chan struct{}, 1)
	lease <- struct{}{}
	return &SharedLineInput{
		reader:          reader,
		lineInput:       NewLineInput(reader, file, stdinIsTerminal),
		file:            file,
		stdinIsTerminal: stdinIsTerminal,
		lease:           lease,
		ready:           stdinReady,
	}
}

func (i *SharedLineInput) ReadLine(prompt string, out io.Writer) (string, error) {
	if i == nil || i.lineInput == nil {
		return "", io.EOF
	}

	release := i.acquire()
	defer release()
	return i.lineInput.ReadLine(prompt, out)
}

// TryReadControlLine only consumes a control line when the terminal has already
// delivered a full line in canonical mode. This keeps foreground polling from
// grabbing the shared stdin lease after a single keystroke and starving
// approval prompts or user-choice prompts that also need exclusive access.
func (i *SharedLineInput) TryReadControlLine() (string, bool, error) {
	if i == nil || i.reader == nil || i.file == nil || !i.stdinIsTerminal {
		return "", false, nil
	}
	if !i.ready(i.file) {
		return "", false, nil
	}

	release, ok := i.tryAcquire()
	if !ok {
		return "", false, nil
	}
	defer release()

	if !i.ready(i.file) {
		return "", false, nil
	}

	line, err := readLine(i.reader)
	return line, true, err
}

func (i *SharedLineInput) acquire() func() {
	<-i.lease
	return func() {
		i.lease <- struct{}{}
	}
}

func (i *SharedLineInput) tryAcquire() (func(), bool) {
	select {
	case <-i.lease:
		return func() {
			i.lease <- struct{}{}
		}, true
	default:
		return nil, false
	}
}

type bufferedLineInput struct {
	reader *bufio.Reader
}

func (i *bufferedLineInput) ReadLine(prompt string, out io.Writer) (string, error) {
	fmt.Fprint(out, prompt)
	return readLine(i.reader)
}

type ttyLineInput struct {
	reader *bufio.Reader
	file   *os.File
}

func (i *ttyLineInput) ReadLine(prompt string, out io.Writer) (string, error) {
	state, err := makeRaw(i.file)
	if err != nil {
		return (&bufferedLineInput{reader: i.reader}).ReadLine(prompt, out)
	}
	defer restoreTerminal(i.file, state)

	fmt.Fprint(out, prompt)

	editor := newLineEditor()
	for {
		b, err := i.reader.ReadByte()
		if err != nil {
			if err == io.EOF && editor.String() != "" {
				fmt.Fprint(out, "\r\n")
				return editor.String(), nil
			}
			return "", err
		}

		action := editor.FeedByte(b)
		if action.Echo != "" {
			fmt.Fprint(out, action.Echo)
		}
		if action.EraseCells > 0 {
			eraseCells(out, action.EraseCells)
		}
		if action.Done {
			fmt.Fprint(out, "\r\n")
			return editor.String(), nil
		}
		if action.EOF {
			fmt.Fprint(out, "\r\n")
			return "", io.EOF
		}
	}
}

type lineEditor struct {
	runes       []rune
	pendingUTF8 []byte
	escapeState int
}

type lineAction struct {
	Echo       string
	EraseCells int
	Done       bool
	EOF        bool
}

func newLineEditor() *lineEditor {
	return &lineEditor{}
}

func (e *lineEditor) FeedByte(b byte) lineAction {
	switch e.escapeState {
	case 1:
		if b == '[' || b == 'O' {
			e.escapeState = 2
		} else {
			e.escapeState = 0
		}
		return lineAction{}
	case 2:
		if b >= '@' && b <= '~' {
			e.escapeState = 0
		}
		return lineAction{}
	}

	switch b {
	case 27:
		e.escapeState = 1
		return lineAction{}
	case '\r', '\n':
		e.pendingUTF8 = nil
		return lineAction{Done: true}
	case 4:
		if len(e.runes) == 0 && len(e.pendingUTF8) == 0 {
			return lineAction{EOF: true}
		}
		return lineAction{}
	case 8, 127:
		return e.backspace()
	case 21:
		return e.clearLine()
	default:
		return e.appendByte(b)
	}
}

func (e *lineEditor) String() string {
	return string(e.runes)
}

func (e *lineEditor) appendByte(b byte) lineAction {
	e.pendingUTF8 = append(e.pendingUTF8, b)
	if !utf8.FullRune(e.pendingUTF8) {
		return lineAction{}
	}

	r, size := utf8.DecodeRune(e.pendingUTF8)
	if r == utf8.RuneError && size == 1 {
		e.pendingUTF8 = e.pendingUTF8[1:]
		return lineAction{}
	}

	e.pendingUTF8 = e.pendingUTF8[size:]
	if r < 0x20 || (r >= 0x7f && r < 0xa0) {
		return lineAction{}
	}

	e.runes = append(e.runes, r)
	return lineAction{Echo: string(r)}
}

func (e *lineEditor) backspace() lineAction {
	if len(e.pendingUTF8) > 0 {
		e.pendingUTF8 = nil
		return lineAction{}
	}
	if len(e.runes) == 0 {
		return lineAction{}
	}

	r := e.runes[len(e.runes)-1]
	e.runes = e.runes[:len(e.runes)-1]
	return lineAction{EraseCells: runeDisplayWidth(r)}
}

func (e *lineEditor) clearLine() lineAction {
	width := 0
	for _, r := range e.runes {
		width += runeDisplayWidth(r)
	}
	e.runes = nil
	e.pendingUTF8 = nil
	return lineAction{EraseCells: width}
}

func eraseCells(out io.Writer, cells int) {
	for i := 0; i < cells; i++ {
		fmt.Fprint(out, "\b \b")
	}
}

func runeDisplayWidth(r rune) int {
	switch {
	case r == '\t':
		return 4
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case r <= 0x7e:
		return 1
	case isWideRune(r):
		return 2
	default:
		return 1
	}
}

func isWideRune(r rune) bool {
	return r >= 0x1100 && (r <= 0x115f ||
		r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6))
}

func readLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		if err == io.EOF && line != "" {
			return line, nil
		}
		return "", err
	}
	return line, nil
}
