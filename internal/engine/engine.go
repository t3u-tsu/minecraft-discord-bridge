// Package engine implements the bridge's domain logic: invitations, guild
// links, and whitelist operations on Minecraft servers.
package engine

import (
	"fmt"
	"sync"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/config"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/rcon"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

const maxConcurrentRCONPerServer = 4

type Engine struct {
	cfg   *config.Config
	store *store.Store

	lockMu         sync.Mutex
	whitelistLocks map[string]*sync.Mutex
	rconSemaphores map[string]chan struct{}
}

func New(cfg *config.Config, st *store.Store) *Engine {
	return &Engine{
		cfg:            cfg,
		store:          st,
		whitelistLocks: make(map[string]*sync.Mutex),
		rconSemaphores: make(map[string]chan struct{}),
	}
}

func (e *Engine) whitelistMutex(server string) *sync.Mutex {
	e.lockMu.Lock()
	defer e.lockMu.Unlock()
	if e.whitelistLocks == nil {
		e.whitelistLocks = make(map[string]*sync.Mutex)
	}
	mu := e.whitelistLocks[server]
	if mu == nil {
		mu = &sync.Mutex{}
		e.whitelistLocks[server] = mu
	}
	return mu
}

func (e *Engine) rconSemaphore(server string) chan struct{} {
	e.lockMu.Lock()
	defer e.lockMu.Unlock()
	if e.rconSemaphores == nil {
		e.rconSemaphores = make(map[string]chan struct{})
	}
	sem := e.rconSemaphores[server]
	if sem == nil {
		sem = make(chan struct{}, maxConcurrentRCONPerServer)
		e.rconSemaphores[server] = sem
	}
	return sem
}

// rconConn is the subset of *rcon.Client the engine needs; dial is a
// variable so tests can substitute a recording fake.
type rconConn interface {
	Execute(command string) (string, error)
	Close() error
}

var dial = func(srv config.Server) (rconConn, error) {
	return rcon.Dial(srv.Network, srv.Address, srv.Password)
}

func (e *Engine) ServerNames() []string {
	names := make([]string, 0, len(e.cfg.Servers))
	for name := range e.cfg.Servers {
		names = append(names, name)
	}
	return names
}

func (e *Engine) server(name string) (config.Server, error) {
	srv, ok := e.cfg.Servers[name]
	if !ok {
		return config.Server{}, fmt.Errorf("server '%s' not found", name)
	}
	return srv, nil
}

func (e *Engine) rconExecute(server string, srv config.Server, command string) (string, error) {
	sem := e.rconSemaphore(server)
	sem <- struct{}{}
	defer func() { <-sem }()

	conn, err := dial(srv)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.Execute(command)
}
