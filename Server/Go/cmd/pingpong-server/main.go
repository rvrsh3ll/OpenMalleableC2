package main

import (
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"openmalleablec2/server/go/openmalleable"
)

const (
	colorBlue  = "\033[34m"
	colorRed   = "\033[31m"
	colorReset = "\033[0m"
)

var (
	malleableServer  *openmalleable.MalleableServer
	currentChallenge string
	challengeMu      sync.Mutex
	randomSource     = rand.New(rand.NewSource(time.Now().UnixNano()))
	randomMu         sync.Mutex
)

func main() {
	if len(os.Args) != 2 {
		fmt.Println("Usage: pingpong-server <profile.profile>")
		os.Exit(1)
	}

	profilePath := os.Args[1]
	printBanner("Ping Pong PoC Server")
	fmt.Printf("[Server] Reading profile file: %s\n", profilePath)

	profileContent, err := os.ReadFile(profilePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[Server] Failed to read profile file: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("[Server] Parsing profile from memory...")
	profile := openmalleable.NewMalleableProfile(string(profileContent))
	malleableServer = openmalleable.NewMalleableServer(profile)

	profileName := profile.ProfileName
	if profileName == "" {
		profileName = "unnamed"
	}
	userAgent := profile.UserAgent
	if userAgent == "" {
		userAgent = "(none)"
	}

	fmt.Printf("[Server] Profile loaded: %s\n", profileName)
	fmt.Printf("[Server] User-Agent: %s\n", userAgent)
	fmt.Println("[Server] Listening on http://127.0.0.1:8080")
	fmt.Println("[Server] Waiting for agent check-in...")

	http.HandleFunc("/", handle)
	if err := http.ListenAndServe("127.0.0.1:8080", nil); err != nil {
		fmt.Fprintf(os.Stderr, "[Server] Listen failed: %v\n", err)
		os.Exit(1)
	}
}

func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if malleableServer == nil {
		logLine("[Server] Malleable server not initialized.")
		sendResponse(w, openmalleable.HttpResponse{StatusCode: 500, Headers: map[string]string{}})
		return
	}

	logLine(fmt.Sprintf("\n[DEBUG] %s request received!", r.Method))
	body, err := io.ReadAll(r.Body)
	if err != nil {
		logLine(fmt.Sprintf("[Server] Error reading request body: %v", err))
		sendResponse(w, openmalleable.HttpResponse{StatusCode: 500, Headers: map[string]string{}})
		return
	}
	httpRequest := openmalleable.NewHTTPRequestFromHTTP(r, body)
	logColored("[DEBUG] Raw HTTP request:\n"+formatRequestText(r, httpRequest), colorBlue)

	logLine("\n" + strings.Repeat("=", 60))
	logLine(fmt.Sprintf("[Server] Received %s %s", r.Method, httpRequest.Path))
	logLine(strings.Repeat("=", 60))

	if r.Method == http.MethodGet {
		handleGet(w, httpRequest)
		return
	}
	handlePost(w, httpRequest)
}

func handleGet(w http.ResponseWriter, request openmalleable.HttpRequest) {
	metadata, err := malleableServer.ExtractMetadata(request, "default")
	if err != nil {
		handleError(w, "GET", err)
		return
	}

	logLine(fmt.Sprintf("[Server] Extracted metadata (%d bytes):", len(metadata)))
	logLine("[Server] " + string(metadata))

	randomChallenge := randomString(32)
	challengeMu.Lock()
	currentChallenge = randomChallenge
	challengeMu.Unlock()

	tasks := []byte(randomChallenge)
	logLine("[Server] Generated challenge: " + randomChallenge)
	logLine(fmt.Sprintf("[Server] Sending task (%d bytes):", len(tasks)))
	logLine(fmt.Sprintf("[Server] \"%s\"", randomChallenge))

	response, err := malleableServer.BuildGetResponse(tasks, "default")
	if err != nil {
		handleError(w, "GET", err)
		return
	}
	logColored("[DEBUG] Raw HTTP response:\n"+formatResponseText(response), colorRed)
	sendResponse(w, response)
}

func handlePost(w http.ResponseWriter, request openmalleable.HttpRequest) {
	sessionID, err := malleableServer.ExtractSessionID(request, "default")
	if err != nil {
		handleError(w, "POST", err)
		return
	}
	output, err := malleableServer.ExtractOutput(request, "default")
	if err != nil {
		handleError(w, "POST", err)
		return
	}

	logLine(fmt.Sprintf("[Server] Extracted session ID (%d bytes):", len(sessionID)))
	logLine("[Server] " + string(sessionID))
	logLine(fmt.Sprintf("[Server] Extracted task output (%d bytes):", len(output)))
	logLine("[Server] " + string(output))

	outputString := string(output)
	var confirmation []byte

	challengeMu.Lock()
	challenge := currentChallenge
	challengeMu.Unlock()

	if challenge != "" {
		reversedChallenge := reverseString(challenge)
		logLine("[Server] Original challenge: " + challenge)
		logLine("[Server] Expected reversed:  " + reversedChallenge)

		if strings.Contains(outputString, reversedChallenge) {
			logLine("[Server] SUCCESS! Verified reversed challenge in output")
			confirmation = []byte("CONFIRMED: Task completed successfully! Received reversed string correctly")
		} else {
			logLine(fmt.Sprintf("[Server] WARNING: Reversed challenge '%s' not found in output", reversedChallenge))
			logLine("[Server] Received: " + outputString)
			confirmation = []byte("CONFIRMED: Output received (verification failed)")
		}
	} else {
		logLine("[Server] WARNING: No challenge set")
		confirmation = []byte("CONFIRMED: Output received (no challenge)")
	}

	logLine(fmt.Sprintf("[Server] Sending confirmation (%d bytes)", len(confirmation)))
	response, err := malleableServer.BuildPostResponse(confirmation, "default")
	if err != nil {
		handleError(w, "POST", err)
		return
	}
	logColored("[DEBUG] Raw HTTP response:\n"+formatResponseText(response), colorRed)
	sendResponse(w, response)
}

func handleError(w http.ResponseWriter, method string, err error) {
	if _, ok := err.(*openmalleable.ProfileMismatchError); ok {
		logLine("[Server] UNKNOWN REQUEST DID NOT MATCH PROFILE! " + err.Error())
		logColored("[DEBUG] Raw HTTP response:\nHTTP/1.1 404 Not Found\r\n\r\n", colorRed)
		sendResponse(w, openmalleable.HttpResponse{StatusCode: 404, Headers: map[string]string{}})
		return
	}

	logLine(fmt.Sprintf("[Server] Error handling %s: %v", method, err))
	logColored("[DEBUG] Raw HTTP response:\nHTTP/1.1 500 Internal Server Error\r\n\r\n", colorRed)
	sendResponse(w, openmalleable.HttpResponse{StatusCode: 500, Headers: map[string]string{}})
}

func sendResponse(w http.ResponseWriter, response openmalleable.HttpResponse) {
	body := response.Body
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
	for _, header := range response.HeaderList {
		w.Header().Set(header.Key, header.Value)
	}
	if response.StatusCode == 0 {
		response.StatusCode = 200
	}
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(body)
}

func formatRequestText(r *http.Request, httpRequest openmalleable.HttpRequest) string {
	lines := []string{fmt.Sprintf("%s %s HTTP/1.1", httpRequest.Method, fullPath(r))}
	for key, values := range r.Header {
		for _, value := range values {
			lines = append(lines, fmt.Sprintf("%s: %s", key, value))
		}
	}
	if r.Host != "" {
		lines = append(lines, "Host: "+r.Host)
	}
	lines = append(lines, "")
	if len(httpRequest.Body) > 0 {
		lines = append(lines, string(httpRequest.Body))
	}
	return strings.Join(lines, "\r\n")
}

func formatResponseText(response openmalleable.HttpResponse) string {
	reason := http.StatusText(response.StatusCode)
	statusLine := fmt.Sprintf("HTTP/1.1 %d", response.StatusCode)
	if reason != "" {
		statusLine += " " + reason
	}

	lines := []string{statusLine, fmt.Sprintf("Content-Length: %d", len(response.Body))}
	for _, header := range response.HeaderList {
		lines = append(lines, fmt.Sprintf("%s: %s", header.Key, header.Value))
	}
	lines = append(lines, "")
	if len(response.Body) > 0 {
		lines = append(lines, string(response.Body))
	}
	return strings.Join(lines, "\r\n")
}

func printBanner(title string) {
	fmt.Println(strings.Repeat("=", 60))
	fmt.Println(title)
	fmt.Println(strings.Repeat("=", 60))
}

func logLine(message string) {
	fmt.Println(message)
}

func logColored(message, color string) {
	if stdoutIsTerminal() {
		logLine(color + message + colorReset)
		return
	}
	logLine(message)
}

func stdoutIsTerminal() bool {
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func randomString(length int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	randomMu.Lock()
	defer randomMu.Unlock()

	var b strings.Builder
	for i := 0; i < length; i++ {
		b.WriteByte(alphabet[randomSource.Intn(len(alphabet))])
	}
	return b.String()
}

func reverseString(s string) string {
	runes := []rune(s)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

func fullPath(r *http.Request) string {
	if r.URL.RawQuery != "" {
		return r.URL.Path + "?" + r.URL.RawQuery
	}
	return r.URL.Path + "?"
}
