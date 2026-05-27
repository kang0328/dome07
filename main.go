package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log"
	"math/big"
	"net/http"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

type Event struct {
	ID           int           `json:"id"`
	Code         string        `json:"code"`
	Name         string        `json:"name"`
	GroupCount   int           `json:"group_count"`
	Grouped      bool          `json:"grouped"`
	Participants []Participant `json:"participants"`
}

type Participant struct {
	ID      int    `json:"id"`
	EventID int    `json:"event_id"`
	Name    string `json:"name"`
	GroupID int    `json:"group_id"`
}

type GroupResult struct {
	GroupID      int           `json:"group_id"`
	Participants []Participant `json:"participants"`
}

var (
	db *sql.DB
	mu sync.Mutex
)

func main() {
	var err error
	db, err = sql.Open("sqlite3", "./teamup.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	initDB()

	http.HandleFunc("/api/events", handleEvents)
	http.HandleFunc("/api/events/", handleEventRouter)

	fs := http.FileServer(http.Dir("./static"))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFile(w, r, "./static/index.html")
			return
		}
		fs.ServeHTTP(w, r)
	})

	log.Println("Server running on http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func initDB() {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			code TEXT UNIQUE NOT NULL,
			name TEXT NOT NULL,
			group_count INTEGER DEFAULT 0,
			grouped INTEGER DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS participants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			event_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			group_id INTEGER DEFAULT -1,
			FOREIGN KEY (event_id) REFERENCES events(id)
		)`,
	}
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			log.Fatal(err)
		}
	}
}

func generateCode() string {
	b := make([]byte, 4)
	rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

func writeError(w http.ResponseWriter, message string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, "方法不允许", http.StatusMethodNotAllowed)
		return
	}

	var input struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, "请求格式错误", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(input.Name) == "" {
		writeError(w, "请输入活动名称", http.StatusBadRequest)
		return
	}

	code := generateCode()
	for {
		var count int
		db.QueryRow("SELECT COUNT(*) FROM events WHERE code = ?", code).Scan(&count)
		if count == 0 {
			break
		}
		code = generateCode()
	}

	result, err := db.Exec("INSERT INTO events (code, name) VALUES (?, ?)", code, input.Name)
	if err != nil {
		writeError(w, "创建活动失败", http.StatusInternalServerError)
		return
	}

	id, _ := result.LastInsertId()
	event := Event{
		ID:   int(id),
		Code: code,
		Name: input.Name,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(event)
}

func handleEventRouter(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/events/"), "/")
	code := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	var eventID int
	err := db.QueryRow("SELECT id FROM events WHERE code = ?", code).Scan(&eventID)
	if err == sql.ErrNoRows {
		writeError(w, "活动不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		writeError(w, "服务器错误", http.StatusInternalServerError)
		return
	}

	switch {
	case action == "participants" && r.Method == http.MethodPost:
		addParticipant(w, r, eventID)
	case action == "groups" && r.Method == http.MethodPost:
		groupParticipants(w, r, eventID)
	case action == "regroup" && r.Method == http.MethodPost:
		regroup(w, r, eventID)
	case action == "" && r.Method == http.MethodGet:
		getEvent(w, code)
	default:
		writeError(w, "方法不允许", http.StatusMethodNotAllowed)
	}
}

func getEvent(w http.ResponseWriter, code string) {
	var event Event
	err := db.QueryRow("SELECT id, code, name, group_count, grouped FROM events WHERE code = ?", code).
		Scan(&event.ID, &event.Code, &event.Name, &event.GroupCount, &event.Grouped)
	if err != nil {
		writeError(w, "获取活动失败", http.StatusInternalServerError)
		return
	}

	rows, err := db.Query("SELECT id, event_id, name, group_id FROM participants WHERE event_id = ? ORDER BY id", event.ID)
	if err != nil {
		writeError(w, "获取参与者列表失败", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	event.Participants = []Participant{}
	for rows.Next() {
		var p Participant
		rows.Scan(&p.ID, &p.EventID, &p.Name, &p.GroupID)
		event.Participants = append(event.Participants, p)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(event)
}

func addParticipant(w http.ResponseWriter, r *http.Request, eventID int) {
	var input struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, "请求格式错误", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(input.Name) == "" {
		writeError(w, "请输入你的名字", http.StatusBadRequest)
		return
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM participants WHERE event_id = ? AND name = ?", eventID, input.Name).Scan(&count)
	if count > 0 {
		writeError(w, "这个名字已经有人用了，换一个吧", http.StatusConflict)
		return
	}

	result, err := db.Exec("INSERT INTO participants (event_id, name) VALUES (?, ?)", eventID, input.Name)
	if err != nil {
		writeError(w, "加入失败", http.StatusInternalServerError)
		return
	}

	id, _ := result.LastInsertId()
	p := Participant{
		ID:      int(id),
		EventID: eventID,
		Name:    input.Name,
		GroupID: -1,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}

func groupParticipants(w http.ResponseWriter, r *http.Request, eventID int) {
	mu.Lock()
	defer mu.Unlock()

	var input struct {
		GroupCount int `json:"group_count"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, "请求格式错误", http.StatusBadRequest)
		return
	}

	if input.GroupCount < 2 {
		writeError(w, "至少分成2队", http.StatusBadRequest)
		return
	}

	rows, err := db.Query("SELECT id, event_id, name, group_id FROM participants WHERE event_id = ? ORDER BY id", eventID)
	if err != nil {
		writeError(w, "获取参与者列表失败", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var participants []Participant
	for rows.Next() {
		var p Participant
		rows.Scan(&p.ID, &p.EventID, &p.Name, &p.GroupID)
		participants = append(participants, p)
	}

	if len(participants) < input.GroupCount {
		writeError(w, "人数不够分组", http.StatusBadRequest)
		return
	}

	shuffle(participants)

	groupSize := len(participants) / input.GroupCount
	remainder := len(participants) % input.GroupCount

	idx := 0
	for g := 0; g < input.GroupCount; g++ {
		size := groupSize
		if g < remainder {
			size++
		}
		for i := 0; i < size; i++ {
			if idx < len(participants) {
				db.Exec("UPDATE participants SET group_id = ? WHERE id = ?", g, participants[idx].ID)
				idx++
			}
		}
	}

	db.Exec("UPDATE events SET group_count = ?, grouped = 1 WHERE id = ?", input.GroupCount, eventID)

	results := buildGroupResults(eventID, input.GroupCount)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

func regroup(w http.ResponseWriter, r *http.Request, eventID int) {
	mu.Lock()
	defer mu.Unlock()

	var groupCount int
	err := db.QueryRow("SELECT group_count FROM events WHERE id = ?", eventID).Scan(&groupCount)
	if err != nil || groupCount == 0 {
		writeError(w, "请先分组", http.StatusBadRequest)
		return
	}

	db.Exec("UPDATE participants SET group_id = -1 WHERE event_id = ?", eventID)

	rows, err := db.Query("SELECT id, event_id, name, group_id FROM participants WHERE event_id = ? ORDER BY id", eventID)
	if err != nil {
		writeError(w, "获取参与者列表失败", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var participants []Participant
	for rows.Next() {
		var p Participant
		rows.Scan(&p.ID, &p.EventID, &p.Name, &p.GroupID)
		participants = append(participants, p)
	}

	shuffle(participants)

	groupSize := len(participants) / groupCount
	remainder := len(participants) % groupCount

	idx := 0
	for g := 0; g < groupCount; g++ {
		size := groupSize
		if g < remainder {
			size++
		}
		for i := 0; i < size; i++ {
			if idx < len(participants) {
				db.Exec("UPDATE participants SET group_id = ? WHERE id = ?", g, participants[idx].ID)
				idx++
			}
		}
	}

	db.Exec("UPDATE events SET grouped = 1 WHERE id = ?", eventID)

	results := buildGroupResults(eventID, groupCount)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

func shuffle(arr []Participant) {
	for i := len(arr) - 1; i > 0; i-- {
		j, _ := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		arr[i], arr[j.Int64()] = arr[j.Int64()], arr[i]
	}
}

func buildGroupResults(eventID, groupCount int) []GroupResult {
	results := make([]GroupResult, groupCount)
	for g := 0; g < groupCount; g++ {
		results[g].GroupID = g
		results[g].Participants = []Participant{}
	}

	rows, _ := db.Query("SELECT id, event_id, name, group_id FROM participants WHERE event_id = ? ORDER BY group_id, id", eventID)
	defer rows.Close()

	for rows.Next() {
		var p Participant
		rows.Scan(&p.ID, &p.EventID, &p.Name, &p.GroupID)
		if p.GroupID >= 0 && p.GroupID < groupCount {
			results[p.GroupID].Participants = append(results[p.GroupID].Participants, p)
		}
	}

	return results
}
