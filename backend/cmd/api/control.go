package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const agentLease = 15 * time.Second

type controller struct {
	db       *sql.DB
	mac      string
	mu       sync.Mutex
	session  string
	seen     time.Time
	started  time.Time
	activity string
}

type powerOrder struct {
	ID      string `json:"id"`
	Mode    string `json:"mode"`
	DelayMS int    `json:"delay_ms"`
	Due     int64  `json:"-"`
	Expires int64  `json:"-"`
}

func newController(db *sql.DB, mac string) (*controller, error) {
	if mac != "" {
		parsed, err := net.ParseMAC(mac)
		if err != nil || len(parsed) != 6 {
			return nil, errors.New("REMOTE_PC_MAC inválida")
		}
		mac = parsed.String()
	}
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS pulso_agent (
		id INTEGER PRIMARY KEY CHECK (id=1), pairing TEXT NOT NULL DEFAULT '',
		pairing_until INTEGER NOT NULL DEFAULT 0, token TEXT NOT NULL DEFAULT '');
		INSERT OR IGNORE INTO pulso_agent(id) VALUES (1);
		CREATE TABLE IF NOT EXISTS pulso_order (
		slot INTEGER PRIMARY KEY CHECK (slot=1), id TEXT NOT NULL, session TEXT NOT NULL, mode TEXT NOT NULL,
		delay INTEGER NOT NULL, due INTEGER NOT NULL, expires INTEGER NOT NULL);`)
	return &controller{db: db, mac: mac}, err
}

func randomKey() string {
	var bytes [24]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(bytes[:])
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func bad(w http.ResponseWriter, status int, message string) {
	write(w, status, map[string]string{"error": message})
}

func readControl(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if json.NewDecoder(r.Body).Decode(value) != nil {
		bad(w, 400, "Petición inválida")
		return false
	}
	return true
}

func (c *controller) agent(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	action := r.PathValue("action")
	if c.mac == "" {
		bad(w, 503, "PC sin configurar")
		return
	}
	if action == "pair" {
		var body struct {
			Code string `json:"code"`
		}
		if !readControl(w, r, &body) {
			return
		}
		var expected string
		var until int64
		if err := c.db.QueryRow("SELECT pairing,pairing_until FROM pulso_agent WHERE id=1").Scan(&expected, &until); err != nil {
			bad(w, 500, "No se pudo leer la vinculación")
			return
		}
		if until <= time.Now().UnixMilli() || subtle.ConstantTimeCompare([]byte(expected), []byte(digest(strings.TrimSpace(body.Code)))) != 1 {
			bad(w, 401, "Código de vinculación inválido o caducado")
			return
		}
		token := randomKey()
		tx, err := c.db.Begin()
		if err != nil {
			bad(w, 500, "No se pudo vincular el PC")
			return
		}
		defer tx.Rollback()
		_, err = tx.Exec("UPDATE pulso_agent SET pairing='',pairing_until=0,token=? WHERE id=1", digest(token))
		if err == nil {
			_, err = tx.Exec("DELETE FROM pulso_order")
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			bad(w, 500, "No se pudo vincular el PC")
			return
		}
		c.session = ""
		c.seen = time.Time{}
		write(w, 201, map[string]string{"token": token})
		return
	}
	var expected string
	if err := c.db.QueryRow("SELECT token FROM pulso_agent WHERE id=1").Scan(&expected); err != nil {
		bad(w, 500, "No se pudo verificar el daemon")
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 48 || subtle.ConstantTimeCompare([]byte(expected), []byte(digest(token))) != 1 {
		bad(w, 401, "Daemon sin vincular")
		return
	}
	var body struct {
		Session  string `json:"session"`
		Activity string `json:"activity"`
		IdleMS   int64  `json:"idle_ms"`
		OrderID  string `json:"order_id"`
	}
	if !readControl(w, r, &body) {
		return
	}
	if len(body.Session) != 32 {
		bad(w, 400, "Sesión inválida")
		return
	}
	now := time.Now()
	switch action {
	case "heartbeat":
		if c.session != "" && c.session != body.Session {
			if _, err := c.db.Exec("DELETE FROM pulso_order"); err != nil {
				bad(w, 500, "No se pudo retirar la orden anterior")
				return
			}
		}
		if c.session != body.Session {
			c.started = now
		}
		c.session, c.seen = body.Session, now
		c.activity = body.Activity
		if len(c.activity) > 128 {
			c.activity = ""
		}
		order, err := c.order(now)
		if err != nil {
			bad(w, 500, "No se pudo leer la orden")
			return
		}
		if order != nil && order.Due > now.UnixMilli() {
			order = nil
		}
		write(w, 200, map[string]any{"order": order})
	case "claim":
		if c.session != body.Session || now.Sub(c.seen) >= agentLease {
			bad(w, 409, "La sesión ya no está activa")
			return
		}
		order, err := c.order(now)
		if err != nil {
			bad(w, 500, "No se pudo leer la orden")
			return
		}
		if order == nil || order.ID != body.OrderID || now.UnixMilli() < order.Due ||
			(order.Mode == "idle" && body.IdleMS < int64(order.DelayMS)) {
			bad(w, 409, "La orden aún no está disponible")
			return
		}
		if _, err = c.db.Exec("DELETE FROM pulso_order WHERE id=?", order.ID); err != nil {
			bad(w, 500, "No se pudo reclamar la orden")
			return
		}
		write(w, 200, order)
	default:
		bad(w, 404, "Ruta desconocida")
	}
}

func (c *controller) order(now time.Time) (*powerOrder, error) {
	var order powerOrder
	err := c.db.QueryRow("SELECT id,mode,delay,due,expires FROM pulso_order WHERE slot=1 AND session=? AND expires>?", c.session, now.UnixMilli()).
		Scan(&order.ID, &order.Mode, &order.DelayMS, &order.Due, &order.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &order, err
}

func (c *controller) local() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /presence", c.presence)
	mux.HandleFunc("POST /pair", c.pairCode)
	mux.HandleFunc("POST /power", c.schedule)
	return mux
}

func (c *controller) presence(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var token string
	if err := c.db.QueryRow("SELECT token FROM pulso_agent WHERE id=1").Scan(&token); err != nil {
		bad(w, 500, "No se pudo leer la presencia")
		return
	}
	online := time.Since(c.seen) < agentLease
	activity := ""
	if online {
		activity = c.activity
	}
	write(w, 200, map[string]any{"online": online, "linked": token != "", "activity": activity, "session_started_ms": c.started.UnixMilli()})
}

func (c *controller) pairCode(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mac == "" {
		bad(w, 503, "PC sin configurar")
		return
	}
	if time.Since(c.seen) < agentLease {
		bad(w, 409, "Ya hay un daemon conectado a este equipo")
		return
	}
	code := randomKey()
	if _, err := c.db.Exec("UPDATE pulso_agent SET pairing=?,pairing_until=? WHERE id=1", digest(code), time.Now().Add(10*time.Minute).UnixMilli()); err != nil {
		bad(w, 500, "No se pudo generar el código")
		return
	}
	write(w, 201, map[string]string{"code": code})
}

func (c *controller) schedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MAC       string `json:"mac"`
		Mode      string `json:"mode"`
		Delay     *int   `json:"delay_seconds"`
		QueueIdle bool   `json:"queue_idle"`
	}
	if !readControl(w, r, &body) {
		return
	}
	parsed, err := net.ParseMAC(body.MAC)
	if err != nil || parsed.String() != c.mac {
		bad(w, 404, "Equipo sin apagado remoto")
		return
	}
	delay := 0
	switch body.Mode {
	case "idle":
		delay = 600
		if body.Delay != nil {
			delay = *body.Delay
		}
		if delay < 1 || delay > 86400 {
			bad(w, 400, "Demora inválida")
			return
		}
	case "immediate":
		if body.Delay != nil && *body.Delay != 0 || body.QueueIdle {
			bad(w, 400, "Demora inválida")
			return
		}
	default:
		bad(w, 400, "Modo de apagado inválido")
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if now.Sub(c.seen) >= agentLease {
		bad(w, 409, "El daemon de Pulso no está conectado")
		return
	}
	current, err := c.order(now)
	if err != nil {
		bad(w, 500, "No se pudo leer la orden")
		return
	}
	if current != nil && (current.Mode == "immediate" || body.Mode == "idle") {
		write(w, 202, current)
		return
	}
	due := now.Add(time.Duration(delay) * time.Second)
	// n8n ya ha esperado el plazo de la cola. Windows sigue comprobando su inactividad.
	if body.QueueIdle {
		due = now
	}
	expires := due.Add(30 * time.Second)
	if body.Mode == "idle" && !body.QueueIdle {
		expires = due.Add(time.Hour)
	}
	order := powerOrder{ID: randomKey(), Mode: body.Mode, DelayMS: delay * 1000, Due: due.UnixMilli(), Expires: expires.UnixMilli()}
	if _, err = c.db.Exec("INSERT OR REPLACE INTO pulso_order(slot,id,session,mode,delay,due,expires) VALUES(1,?,?,?,?,?,?)",
		order.ID, c.session, order.Mode, order.DelayMS, order.Due, order.Expires); err != nil {
		bad(w, 500, "No se pudo guardar la orden")
		return
	}
	write(w, 202, order)
}
