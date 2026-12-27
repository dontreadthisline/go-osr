// Package services applies request policies to a shared multimodal network.
package services

import (
	"context"
	"errors"
	"time"

	"wayrouter/internal/routing"
)

type Service struct {
	net   *routing.Network
	slots chan struct{}
	limit int
}

func Open(dir, navDir string, concurrency, expansions int) (*Service, error) {
	if concurrency <= 0 || expansions <= 0 {
		return nil, errors.New("limits must be positive")
	}
	n, err := routing.OpenNetwork(dir, navDir)
	if err != nil {
		return nil, err
	}
	return &Service{net: n, slots: make(chan struct{}, concurrency), limit: expansions}, nil
}

// Acquire reserves a slot through response encoding, which can itself hold
// a large geometry in memory. Health checks bypass this shared budget.
func (s *Service) Acquire() (release func(), ok bool) {
	select {
	case s.slots <- struct{}{}:
		return func() { <-s.slots }, true
	default:
		return nil, false
	}
}

func (s *Service) Size() (ways, nodes int) { return s.net.Size() }

type RouteRequest struct {
	Start, Destination          routing.Location
	Profile, Direction, Routing string
	Max                         int
	FootSpeed                   *float64
	Uturn                       bool
}

type Unsupported string

func (e Unsupported) Error() string { return string(e) }

func (s *Service) Route(ctx context.Context, req RouteRequest) (routing.Collection, error) {
	if req.Routing != "dijkstra" {
		return routing.Collection{}, Unsupported("routing algorithm not supported: " + req.Routing)
	}
	if !s.net.Supports(req.Profile) {
		return routing.Collection{}, Unsupported("unknown profile: " + req.Profile)
	}
	switch req.Direction {
	case "forward":
	case "backward":
		req.Start, req.Destination = req.Destination, req.Start
	default:
		return routing.Collection{}, Unsupported("unknown direction: " + req.Direction)
	}
	speed := 1.2
	if req.FootSpeed != nil {
		speed = *req.FootSpeed
	}
	if req.Profile == "wheelchair" && speed == 1.2 {
		speed = .8
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return s.net.Travel(ctx, req.Start, req.Destination, routing.TravelOptions{
		Profile: req.Profile, FootSpeed: speed, Uturn: req.Uturn, MaxCost: req.Max, Expansions: s.limit,
	})
}

func (s *Service) Query(layer routing.Layer, b routing.Bounds, level *float64) (any, error) {
	return s.net.Query(layer, b, level)
}
