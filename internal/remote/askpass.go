package remote

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ssh asks for a host key decision or a key's passphrase through the
// program in SSH_ASKPASS. The app names itself there: run that way, it
// passes the question to the app over a private socket and prints the
// answer. Answers are never stored.
const (
	askpassSocketEnv = "AIS_ASKPASS_SOCKET"
	askpassTokenEnv  = "AIS_ASKPASS_TOKEN"
)

// Prompt is a question ssh asks.
type Prompt struct {
	Text string `json:"text"`
	// Confirm is a yes-or-no question, such as trusting a new host key.
	Confirm bool `json:"confirm"`
}

// Asker answers ssh's questions for a machine; ok false declines.
type Asker func(ctx context.Context, m Machine, p Prompt) (answer string, ok bool)

type interactiveKey struct{}

// Interactive marks a dial the user is waiting for, so ssh may ask them
// questions. Other dials, such as reconnecting in the background, never ask.
func Interactive(ctx context.Context) context.Context {
	return context.WithValue(ctx, interactiveKey{}, true)
}

func interactive(ctx context.Context) bool {
	on, _ := ctx.Value(interactiveKey{}).(bool)
	return on
}

func newPrompt(text string) Prompt {
	text = strings.TrimSpace(text)
	return Prompt{Text: text, Confirm: strings.Contains(text, "(yes/no")}
}

type askpassRequest struct {
	Token  string `json:"token"`
	Prompt string `json:"prompt"`
}

type askpassReply struct {
	OK     bool   `json:"ok"`
	Answer string `json:"answer"`
}

// askpassServer passes ssh's questions for one dial to an Asker.
type askpassServer struct {
	dir      string
	socket   string
	token    string
	listener net.Listener
	wait     sync.WaitGroup
}

// startAskpass listens for ssh's questions. While one waits for the user,
// pause and resume stop the dial's clock.
func startAskpass(ctx context.Context, m Machine, ask Asker, pause, resume func()) (*askpassServer, error) {
	dir, err := os.MkdirTemp("", "aisask")
	if err != nil {
		return nil, err
	}
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	s := &askpassServer{dir: dir, socket: filepath.Join(dir, "s"), token: hex.EncodeToString(secret)}
	if s.listener, err = net.Listen("unix", s.socket); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	s.wait.Add(1)
	go func() {
		defer s.wait.Done()
		for {
			conn, err := s.listener.Accept()
			if err != nil {
				return
			}
			s.wait.Add(1)
			go func() {
				defer s.wait.Done()
				defer conn.Close()
				var request askpassRequest
				if json.NewDecoder(conn).Decode(&request) != nil || request.Token != s.token {
					return
				}
				pause()
				answer, ok := ask(ctx, m, newPrompt(request.Prompt))
				resume()
				_ = json.NewEncoder(conn).Encode(askpassReply{OK: ok, Answer: answer})
			}()
		}
	}()
	return s, nil
}

// env is what ssh needs to ask through this server.
func (s *askpassServer) env(program string) []string {
	return []string{
		"SSH_ASKPASS=" + program,
		"SSH_ASKPASS_REQUIRE=force",
		askpassSocketEnv + "=" + s.socket,
		askpassTokenEnv + "=" + s.token,
	}
}

func (s *askpassServer) close() {
	_ = s.listener.Close()
	s.wait.Wait()
	_ = os.RemoveAll(s.dir)
}

// AskpassMain is the app run by ssh as its SSH_ASKPASS program: it asks the
// app that started ssh, prints the answer and exits. It returns false, doing
// nothing, when the app was started any other way; call it first in main.
func AskpassMain() bool {
	socket := os.Getenv(askpassSocketEnv)
	if socket == "" {
		return false
	}
	os.Exit(askpass(socket, os.Getenv(askpassTokenEnv), strings.Join(os.Args[1:], " ")))
	return true
}

func askpass(socket, token, prompt string) int {
	conn, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ais: the app that asked is gone")
		return 1
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(askpassRequest{Token: token, Prompt: prompt}); err != nil {
		return 1
	}
	var reply askpassReply
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&reply); err != nil || !reply.OK {
		return 1
	}
	fmt.Println(reply.Answer)
	return 0
}
