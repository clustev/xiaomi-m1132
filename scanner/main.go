package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const spool = "/opt/var/spool/hp-airscan"
const root = "/eSCL/ScanJobs"
const ns = `xmlns:scan="http://schemas.hp.com/imaging/escl/2011/05/03" xmlns:pwg="http://www.pwg.org/schemas/2010/12/sm"`
const version = "<pwg:Version>2.63</pwg:Version>"
const model = "HP LaserJet Professional M1132 MFP"
const jpegType = "image/jpeg"
const pdfType = "application/pdf"

// Starts after encoding. A successful NextDocument frees the slot immediately.
const resultTTL = 30 * time.Second

var ip, uuid string
var mu sync.Mutex
var current *job
var ipc = os.NewFile(3, "private")

type settings struct {
	XMLName xml.Name `xml:"ScanSettings"`
	X       int      `xml:"XResolution"`
	Y       int      `xml:"YResolution"`
	Color   string   `xml:"ColorMode"`
	Format  string   `xml:"DocumentFormat"`
	Ext     string   `xml:"DocumentFormatExt"`
	Source  string   `xml:"InputSource"`
	Regions []region `xml:"ScanRegions>ScanRegion"`
}
type region struct {
	X      int `xml:"XOffset"`
	Y      int `xml:"YOffset"`
	Width  int
	Height int
}
type job struct {
	id, owner, state, mime string
	dpi                    int
	args                   string
	start                  time.Time
	done                   chan struct{}
	file                   *os.File
	jpegSize               int64
	prefix, suffix         []byte
	encoder                *exec.Cmd
}

func (j *job) close() {
	if j.file != nil {
		j.file.Close()
		j.file = nil
	}
}
func capabilities() string {
	return xml.Header + "<scan:ScannerCapabilities " + ns + ">" + version +
		"<pwg:MakeAndModel>" + model + "</pwg:MakeAndModel><pwg:SerialNumber>M1132-" + uuid[:12] + "</pwg:SerialNumber><scan:UUID>" + uuid + "</scan:UUID>" +
		`<scan:Platen><scan:PlatenInputCaps>
 <scan:MinWidth>1748</scan:MinWidth><scan:MaxWidth>2550</scan:MaxWidth>
 <scan:MinHeight>1748</scan:MinHeight><scan:MaxHeight>3508</scan:MaxHeight>
 <scan:MaxScanRegions>1</scan:MaxScanRegions><scan:SettingProfiles><scan:SettingProfile>
 <scan:ColorModes><scan:ColorMode>RGB24</scan:ColorMode><scan:ColorMode>Grayscale8</scan:ColorMode></scan:ColorModes>
 <scan:DocumentFormats><pwg:DocumentFormat>image/jpeg</pwg:DocumentFormat><pwg:DocumentFormat>application/pdf</pwg:DocumentFormat>
 <scan:DocumentFormatExt>image/jpeg</scan:DocumentFormatExt><scan:DocumentFormatExt>application/pdf</scan:DocumentFormatExt></scan:DocumentFormats>
 <scan:SupportedResolutions><scan:DiscreteResolutions>
 <scan:DiscreteResolution><scan:XResolution>150</scan:XResolution><scan:YResolution>150</scan:YResolution></scan:DiscreteResolution>
 <scan:DiscreteResolution><scan:XResolution>300</scan:XResolution><scan:YResolution>300</scan:YResolution></scan:DiscreteResolution>
 <scan:DiscreteResolution><scan:XResolution>600</scan:XResolution><scan:YResolution>600</scan:YResolution></scan:DiscreteResolution>
 </scan:DiscreteResolutions></scan:SupportedResolutions>
 <scan:ColorSpaces><scan:ColorSpace>sRGB</scan:ColorSpace></scan:ColorSpaces>
 </scan:SettingProfile></scan:SettingProfiles>
 <scan:SupportedIntents><scan:Intent>Document</scan:Intent><scan:Intent>TextAndGraphic</scan:Intent><scan:Intent>Photo</scan:Intent><scan:Intent>Preview</scan:Intent></scan:SupportedIntents>
 <scan:MaxOpticalXResolution>600</scan:MaxOpticalXResolution><scan:MaxOpticalYResolution>600</scan:MaxOpticalYResolution>
 </scan:PlatenInputCaps></scan:Platen></scan:ScannerCapabilities>`
}
func status(owner string) string {
	mu.Lock()
	defer mu.Unlock()
	state, list := "Idle", ""
	if _, err := os.Stat("/dev/usb/lp0"); err != nil {
		state = "Stopped"
	}
	if j := current; j != nil {
		if j.state == "Processing" || j.encoder != nil {
			state = "Processing"
		}
		if owner == j.owner {
			done, ready := 0, 0
			if j.state == "Completed" {
				done = 1
				if j.file != nil {
					ready = 1
				}
			}
			list = fmt.Sprintf(`<scan:JobInfo><pwg:JobUri>%s/%s</pwg:JobUri><pwg:JobUuid>%s</pwg:JobUuid><scan:Age>%d</scan:Age><pwg:ImagesCompleted>%d</pwg:ImagesCompleted><pwg:ImagesToTransfer>%d</pwg:ImagesToTransfer><pwg:JobState>%s</pwg:JobState></scan:JobInfo>`, root, j.id, j.id, int(time.Since(j.start)/time.Second), done, ready, j.state)
		}
	}
	return xml.Header + "<scan:ScannerStatus " + ns + ">" + version + "<pwg:State>" + state + "</pwg:State><scan:Jobs>" + list + "</scan:Jobs></scan:ScannerStatus>"
}
func makeJob(s settings, owner string) *job {
	if s.X != s.Y || (s.X != 150 && s.X != 300 && s.X != 600) || len(s.Regions) > 1 || (s.Source != "" && s.Source != "Platen") {
		return nil
	}
	if s.Ext != "" {
		s.Format = s.Ext
	}
	if s.Format == "" {
		s.Format = jpegType
	}
	if s.Format != jpegType && s.Format != pdfType {
		return nil
	}
	color := 0
	if s.Color == "RGB24" {
		color = 1
	} else if s.Color != "Grayscale8" {
		return nil
	}
	r := region{0, 0, 2480, 3508}
	if len(s.Regions) > 0 {
		r = s.Regions[0]
	}
	if r.X < 0 || r.Y < 0 || r.X > 802 || r.Y > 1760 || r.Width < 1748 || r.Height < 1748 || r.Width > 2550 || r.Height > 3508 || r.X+r.Width > 2550 || r.Y+r.Height > 3508 {
		return nil
	}
	x, y := (r.X+1)/3, (r.Y+1)/3
	w, h := min((r.Width+1)/3, 850-x), min((r.Height+1)/3, 1169-y)
	id := make([]byte, 16)
	rand.Read(id)
	id[6] = id[6]&15 | 64
	id[8] = id[8]&63 | 128
	return &job{id: fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), owner: owner, state: "Processing", mime: s.Format, dpi: s.X, args: fmt.Sprint(s.X, " ", color, " ", x, " ", y, " ", w, " ", h), start: time.Now(), done: make(chan struct{})}
}

// PDF wraps the JPEG stream directly. No full-size bitmap is retained.
func (j *job) pdf(w, h int, gray bool) {
	space := "DeviceRGB"
	if gray {
		space = "DeviceGray"
	}
	box := fmt.Sprintf("%.2f %.2f", float64(w)*72/float64(j.dpi), float64(h)*72/float64(j.dpi))
	draw := fmt.Sprintf("q %.2f 0 0 %.2f 0 0 cm /Im Do Q\n", float64(w)*72/float64(j.dpi), float64(h)*72/float64(j.dpi))
	var p, t bytes.Buffer
	p.WriteString("%PDF-1.4\n")
	offsets := []int{}
	obj := func(s string) {
		offsets = append(offsets, p.Len())
		fmt.Fprintf(&p, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 " + box + "] /Resources << /XObject << /Im 5 0 R >> >> /Contents 4 0 R >>")
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(draw), draw))
	offsets = append(offsets, p.Len())
	fmt.Fprintf(&p, "5 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n", w, h, space, j.jpegSize)
	t.WriteString("\nendstream\nendobj\n")
	pos := int64(p.Len()+t.Len()) + j.jpegSize
	t.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for _, o := range offsets {
		fmt.Fprintf(&t, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&t, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", pos)
	j.prefix = p.Bytes()
	j.suffix = t.Bytes()
}
func (j *job) scan(f *os.File) error {
	device.Lock()
	defer device.Unlock()
	cached = nil
	lastQuery = time.Time{}
	rd, wr, err := os.Pipe()
	if err != nil {
		return err
	}
	defer rd.Close()
	defer wr.Close()
	cmd := exec.Command("./cjpeg", "-quality", "90")
	cmd.Stdin = rd
	cmd.Stdout = f
	cmd.Stderr = os.Stderr
	mu.Lock()
	if j.state != "Processing" {
		mu.Unlock()
		return errors.New("canceled")
	}
	err = cmd.Start()
	if err == nil {
		j.encoder = cmd
	}
	mu.Unlock()
	if err != nil {
		return err
	}
	rd.Close()
	err = syscall.Sendmsg(int(ipc.Fd()), []byte(j.args), syscall.UnixRights(int(wr.Fd())), nil, 0)
	wr.Close()
	waitErr := cmd.Wait()
	if err != nil {
		return err
	}
	var answer [1]byte
	if _, err = io.ReadFull(ipc, answer[:]); err != nil || answer[0] != 'Y' || waitErr != nil {
		return errors.New("scanner or encoder failed")
	}
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil || end < 32 {
		return errors.New("no image")
	}
	j.jpegSize = end
	var head [18]byte
	if _, err = f.ReadAt(head[:], 0); err != nil {
		return err
	}
	if string(head[6:11]) == "JFIF\x00" {
		head[13] = 1
		binary.BigEndian.PutUint16(head[14:], uint16(j.dpi))
		binary.BigEndian.PutUint16(head[16:], uint16(j.dpi))
		if _, err = f.WriteAt(head[:], 0); err != nil {
			return err
		}
	}
	f.Seek(0, 0)
	dim, err := jpeg.DecodeConfig(f)
	if err != nil {
		return err
	}
	if j.mime == pdfType {
		j.pdf(dim.Width, dim.Height, headGray(j.args))
	}
	_, err = f.Seek(0, 0)
	log.Printf("scan %dx%d %d dpi %s", dim.Width, dim.Height, j.dpi, j.mime)
	return err
}
func headGray(args string) bool { return strings.Fields(args)[1] == "0" }
func (j *job) run() {
	f, err := os.CreateTemp(spool, "scan-")
	if err == nil {
		err = os.Remove(f.Name())
		if err == nil {
			err = j.scan(f)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	j.encoder = nil
	if err != nil || j.state == "Canceled" {
		if f != nil {
			f.Close()
		}
		if j.state != "Canceled" {
			log.Print(err)
			j.state = "Aborted"
		}
	} else {
		j.file = f
		j.state = "Completed"
	}
	close(j.done)
	time.AfterFunc(resultTTL, func() {
		mu.Lock()
		defer mu.Unlock()
		j.close()
		if current == j {
			current = nil
		}
	})
}
func (j *job) cancel() {
	mu.Lock()
	defer mu.Unlock()
	if j.state == "Processing" || j.file != nil {
		j.state = "Canceled"
		if j.encoder != nil {
			j.encoder.Process.Kill()
		}
	}
	j.close()
}
func (j *job) deliver(w http.ResponseWriter, r *http.Request) {
	limit := 115 * time.Second
	if j.dpi == 600 {
		limit = 250 * time.Second
	}
	select {
	case <-j.done:
	case <-r.Context().Done():
		// Browser submissions have no NextDocument URL for a retry.
		if r.Method == http.MethodPost {
			j.cancel()
		}
		return
	case <-time.After(limit):
		if r.Method == http.MethodPost {
			j.cancel()
		}
		w.WriteHeader(504)
		return
	}
	mu.Lock()
	f := j.file
	j.file = nil
	state := j.state
	mu.Unlock()
	if f == nil {
		if state == "Aborted" {
			w.WriteHeader(503)
		} else {
			w.WriteHeader(404)
		}
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", j.mime)
	w.Header().Set("Content-Length", strconv.FormatInt(int64(len(j.prefix)+len(j.suffix))+j.jpegSize, 10))
	w.WriteHeader(200)
	w.Write(j.prefix)
	io.Copy(w, f)
	w.Write(j.suffix)
}

// Only static strings from this table reach HTML or CUPS. The printer's
// localized text may contain arbitrary text and is never forwarded.
type notice struct{ text, reason string }

var hpNotices = map[string]notice{
	"ready":                  {"Готов к печати", ""},
	"processing":             {"Обрабатывает задание", ""},
	"initializing":           {"Идёт подготовка к работе", ""},
	"inPowerSave":            {"Спящий режим", ""},
	"cancelJob":              {"Отмена задания", ""},
	"coolDownMode":           {"Охлаждение принтера", ""},
	"trayEmptyOrOpen":        {"Нет бумаги или открыт лоток. Загрузите бумагу и проверьте лоток.", "media-empty-error"},
	"closeDoorOrCover":       {"Открыта дверца или крышка принтера.", "cover-open-error"},
	"jamInPrinter":           {"Замятие бумаги в принтере.", "media-jam-error"},
	"printerMispick":         {"Не удалось захватить бумагу.", "media-needed-error"},
	"unexpectedSizeInTray":   {"Размер бумаги в лотке не совпадает с заданием.", "media-needed-error"},
	"manuallyFeed":           {"Требуется ручная подача бумаги.", "media-needed-error"},
	"mediaPrompt":            {"Проверьте бумагу в лотке.", "media-needed-error"},
	"rotatePaperInTray":      {"Поверните бумагу в лотке.", "media-needed-error"},
	"outputBinFull":          {"Заполнен выходной лоток.", "output-area-full-error"},
	"manualDuplex":           {"Переверните листы для печати на обороте.", "media-needed-warning"},
	"cartridgeMissing":       {"Установите картридж.", "marker-supply-empty-error"},
	"cartridgeLow":           {"Мало тонера.", "toner-low-warning"},
	"cartridgeVeryLow":       {"Тонер почти закончился.", "toner-low-warning"},
	"replaceCartridgeOut":    {"Тонер закончился. Замените картридж.", "toner-empty-error"},
	"incorrectCartridge":     {"HP сообщает о нестандартном картридже. Если печать работает, замена не требуется.", ""},
	"incompatibleConsumable": {"Несовместимый расходный материал.", ""},
	"unsupportedCartridge":   {"Этот картридж не поддерживается.", ""},
	"usedConsumable":         {"Установлен использованный расходный материал.", ""},
	"missingMemory":          {"Проблема с памятью картриджа.", ""},
	"defectiveMemory":        {"Ошибка памяти картриджа.", ""},
	"insufficientMemory":     {"Недостаточно памяти для задания.", ""},
	"printerError":           {"Ошибка принтера. Проверьте панель HP.", "other-error"},
}

func decodeHP(raw []byte) ([]notice, error) {
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("HP status unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(b) > 65536 {
		return nil, errors.New("bad HP reply")
	}
	var doc struct {
		XMLName xml.Name `xml:"ProductStatusDyn"`
		Status  []string `xml:"Status>StatusCategory"`
		Alerts  []string `xml:"AlertTable>Alert>ProductStatusAlertID"`
	}
	if err = xml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	var out []notice
	seen := map[notice]bool{}
	for _, v := range append(doc.Status, doc.Alerts...) {
		code := strings.TrimSpace(v)
		if code == "" {
			continue
		}
		n, ok := hpNotices[code]
		if !ok {
			n = notice{"Неизвестное состояние. Проверьте панель HP.", ""}
		}
		if !seen[n] {
			out = append(out, n)
			seen[n] = true
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no HP status")
	}
	return out, nil
}

// The broker has a single reply channel. Never queue a status request
// behind a scan or interrupt a running scan. Limit repeated browser polls.
var device sync.Mutex
var lastQuery time.Time
var cached []notice

func readPrinter() ([]notice, error) {
	if !device.TryLock() {
		return nil, errors.New("busy")
	}
	defer device.Unlock()
	if time.Since(lastQuery) < time.Second {
		if len(cached) == 0 {
			return nil, errors.New("retry later")
		}
		return cached, nil
	}
	lastQuery = time.Now()
	cached = nil
	rd, wr, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	err = syscall.Sendmsg(int(ipc.Fd()), []byte("?"), syscall.UnixRights(int(wr.Fd())), nil, 0)
	wr.Close()
	if err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(rd, 65537))
	rd.Close()
	var reply [1]byte
	if _, err = io.ReadFull(ipc, reply[:]); err != nil || reply[0] != 'Y' || readErr != nil || len(raw) > 65536 {
		return nil, errors.New("status failed")
	}
	cached, err = decodeHP(raw)
	return cached, err
}

func showPrinter(w http.ResponseWriter, backend bool) {
	var rows []notice
	failed := false
	if _, err := os.Stat("/dev/usb/lp0"); err != nil {
		rows = []notice{{"Нет подключения к HP по USB. Проверьте питание и кабель.", "offline-error"}}
	} else if v, err := readPrinter(); err == nil {
		rows = v
	} else {
		failed = true
		rows = []notice{{"Нет ответа от HP. Если идёт сканирование, дождитесь его окончания и обновите страницу.", ""}}
	}
	if backend {
		if failed {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		reasons := []string{}
		seen := map[string]bool{}
		for _, n := range rows {
			if n.reason != "" && !seen[n.reason] {
				reasons = append(reasons, n.reason)
				seen[n.reason] = true
			}
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "none")
		}
		fmt.Fprintln(w, strings.Join(reasons, " "))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>HP M1132 · Принтер</title><style>body{background:#edf2f2;font:17px/1.5 system-ui;color:#162e35;margin:6vh auto;padding:24px;max-width:430px}a,b{color:#11685c}h1{font-size:30px;margin:6px 0 20px}p{border-radius:12px;background:white;padding:16px}a{display:inline-block;margin:12px 24px 12px 0}</style><b>HP LASERJET M1132</b><h1>Состояние принтера</h1>`)
	for _, n := range rows {
		fmt.Fprintf(w, "<p>%s</p>", n.text)
	}
	io.WriteString(w, `<a href="/printer">Обновить</a><a href="/">К сканеру</a></html>`)
}

const page = `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>HP M1132 · Сканер</title>
<style>body{background:#edf2f2;font:17px system-ui;color:#162e35;margin:0}main{max-width:430px;margin:6vh auto;padding:24px}b{color:#11685c;font-size:14px}h1{font-size:32px;margin:9px 0 20px}label,select,button{display:block;width:100%;font:inherit}select,button{box-sizing:border-box;border:1px solid #ccd7d7;padding:14px;border-radius:12px;background:white;color:inherit;margin:7px 0 19px}button{background:#07564d;color:white;font-weight:600;cursor:pointer}p{font-size:15px;line-height:1.55}</style>
<main><b>HP LASERJET M1132</b><h1>Сканирование</h1>
<p><a style="color:#11685c" href="/printer">Состояние принтера</a></p>
<form method="post" action="/scan"><label>Режим<select name="color"><option value="Grayscale8">Оттенки серого</option><option value="RGB24">Цветной</option></select></label>
<label>Разрешение, dpi<select name="dpi"><option>150</option><option>300</option><option>600</option></select></label>
<p>Для мелких деталей выберите 600 dpi. Сканирование займёт больше времени, а файл будет крупнее.</p>
<label>Формат<select name="format"><option value="application/pdf">PDF</option><option value="image/jpeg">JPEG</option></select></label>
<button>Сканировать лист</button></form>
<p>Положите лист A4 лицевой стороной вниз и выровняйте по метке на стекле. Нажмите кнопку один раз и дождитесь открытия файла. На iPhone используйте «Поделиться» → «Сохранить в Файлы».</p>
<p>Скан доступен для скачивания один раз. Подключение по HTTP работает в локальной сети без шифрования.</p></main></html>`

func handle(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(r.Host)
	if h, port, e := net.SplitHostPort(host); e == nil && port == "18132" {
		host = h
	}
	if host != ip && strings.TrimSuffix(host, ".") != "hp-m1132.local" {
		w.WriteHeader(403)
		return
	}
	origin := r.Header.Get("Origin")
	if (origin != "" && origin != "http://"+r.Host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		w.WriteHeader(403)
		return
	}
	owner, _, _ := net.SplitHostPort(r.RemoteAddr)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'")
	path := strings.TrimSuffix(r.URL.Path, "/")
	if r.Method == "GET" || r.Method == "HEAD" {
		switch path {
		case "":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if _, err := os.Stat("/dev/usb/lp0"); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				io.WriteString(w, `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>HP M1132</title><h1>Сканер недоступен</h1><p>Включите HP M1132 и проверьте USB-кабель. Когда роутер увидит МФУ, <a href="/">обновите страницу</a>.</p></html>`)
				return
			}
			io.WriteString(w, page)
			return
		case "/printer", "/printer/reasons":
			backend := path == "/printer/reasons"
			if backend && owner != ip {
				w.WriteHeader(403)
				return
			}
			showPrinter(w, backend)
			return
		case "/eSCL/ScannerCapabilities":
			w.Header().Set("Content-Type", "text/xml; charset=utf-8")
			io.WriteString(w, capabilities())
			return
		case "/eSCL/ScannerStatus":
			w.Header().Set("Content-Type", "text/xml; charset=utf-8")
			io.WriteString(w, status(owner))
			return
		}
	}
	if r.Method == "POST" && (path == root || path == "/scan") {
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		var s settings
		if path == "/scan" {
			if origin != "http://"+r.Host || r.ParseForm() != nil {
				w.WriteHeader(403)
				return
			}
			s.X, _ = strconv.Atoi(r.PostForm.Get("dpi"))
			s.Y = s.X
			s.Format = r.PostForm.Get("format")
			s.Color = r.PostForm.Get("color")
		} else {
			b, err := io.ReadAll(r.Body)
			if err != nil || xml.Unmarshal(b, &s) != nil {
				w.WriteHeader(400)
				return
			}
		}
		j := makeJob(s, owner)
		if j == nil {
			w.WriteHeader(400)
			return
		}
		if _, err := os.Stat("/dev/usb/lp0"); err != nil {
			http.Error(w, "HP M1132 offline. Включите МФУ и проверьте USB-кабель.", 503)
			return
		}
		mu.Lock()
		if current != nil && (current.state == "Processing" || current.encoder != nil || current.file != nil) {
			mu.Unlock()
			w.Header().Set("Retry-After", "5")
			http.Error(w, "Scanner busy", 503)
			return
		}
		current = j
		mu.Unlock()
		go j.run()
		if path == "/scan" {
			j.deliver(w, r)
			return
		}
		w.Header().Set("Location", root+"/"+j.id)
		w.WriteHeader(201)
		return
	}
	mu.Lock()
	j := current
	mu.Unlock()
	if j != nil && owner == j.owner {
		if path == root+"/"+j.id+"/NextDocument" && r.Method == "GET" {
			j.deliver(w, r)
			return
		}
		if path == root+"/"+j.id && r.Method == "DELETE" {
			j.cancel()
			w.WriteHeader(200)
			return
		}
	}
	w.WriteHeader(404)
}
func main() {
	if len(os.Args) != 3 || len(os.Args[2]) != 36 {
		os.Exit(1)
	}
	ip, uuid = os.Args[1], os.Args[2]
	addr := net.ParseIP(ip).To4()
	if addr == nil || !addr.IsPrivate() {
		os.Exit(1)
	}
	mask := net.CIDRMask(24, 32)
	netblock := net.IPNet{IP: addr.Mask(mask), Mask: mask}
	ln, err := net.Listen("tcp4", ip+":18132")
	if err != nil {
		log.Fatal(err)
	}
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !netblock.Contains(net.ParseIP(client)) {
			w.WriteHeader(403)
			return
		}
		handle(w, r)
	}), ReadTimeout: 12 * time.Second, WriteTimeout: 310 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16384}
	log.Printf("AirScan ready on %s", ln.Addr())
	log.Fatal(srv.Serve(ln))
}
