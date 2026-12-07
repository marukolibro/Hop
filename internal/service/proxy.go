// Package service holds Hop's business logic. It depends on the core only
// through the Controller interface.
package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"hop/internal/model"
)

// Controller is what the service needs from a running core.
type Controller interface {
	Snapshot(ctx context.Context) (model.Snapshot, error)
	Mode(ctx context.Context) (string, error)
	CatchAll(ctx context.Context) (string, error)
	SelectProxy(ctx context.Context, group string, proxy string) error
	ResetProxy(ctx context.Context, group string) error
	FlushDNSCache(ctx context.Context) error
	Connections(ctx context.Context) (model.Connections, error)
	CloseConnection(ctx context.Context, id string) error
	TestProxyDelay(ctx context.Context, target model.ProxyTarget, testURL string, timeout time.Duration) (int, error)
	StreamTraffic(ctx context.Context, handle func(model.Traffic)) error
}

const (
	// delayTestURL answers 204 with no body, so the delay measures the
	// route rather than the page.
	delayTestURL = "https://www.gstatic.com/generate_204"
	// delayTestWorkers is how many nodes are tested at once. The core takes
	// them all at once; Hop bounds it so a profile of hundreds of nodes does
	// not open hundreds of connections together.
	delayTestWorkers = 32
	// closeConnWorkers bounds concurrent DELETE /connections/<id> calls when
	// closing connections after a node or rule change.
	closeConnWorkers = 16
)

// ProxyService exposes the proxy groups and live traffic of the core.
type ProxyService struct {
	controller Controller
	// catchAll is the Match rule's target as the epoch it was read in last
	// had it; a profile's rules change only with a new epoch.
	catchAllMu sync.Mutex
	catchAll   epochTarget
}

// epochTarget is a value read from the core in one runtime epoch.
type epochTarget struct {
	epoch  int
	target string
	read   bool
}

// NewProxyService returns a service backed by controller.
func NewProxyService(controller Controller) *ProxyService {
	return &ProxyService{controller: controller}
}

// View returns the groups, their nodes by region, the account details and
// the route traffic takes now. epoch is the caller's runtime epoch, which
// moves whenever the core's config or process may have changed: the rules
// are read once in each, not again for the views a delay test refreshes.
func (s *ProxyService) View(ctx context.Context, epoch int) (model.ProxyView, error) {
	var (
		snapshot model.Snapshot
		snapErr  error
		mode     string
		modeErr  error
		wg       sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		mode, modeErr = s.controller.Mode(ctx)
	}()
	snapshot, snapErr = s.controller.Snapshot(ctx)
	wg.Wait()
	if snapErr != nil {
		return model.ProxyView{}, snapErr
	}
	if modeErr != nil {
		return model.ProxyView{}, modeErr
	}
	catchAll := ""
	if mode == model.ModeRule {
		var err error
		catchAll, err = s.catchAllIn(ctx, epoch)
		if err != nil {
			return model.ProxyView{}, err
		}
	}
	return BuildView(snapshot, mode, catchAll), nil
}

// catchAllIn returns the Match rule's target, read from the core once per
// epoch; a failed read is not kept.
func (s *ProxyService) catchAllIn(ctx context.Context, epoch int) (string, error) {
	s.catchAllMu.Lock()
	cached := s.catchAll
	s.catchAllMu.Unlock()
	if cached.read && cached.epoch == epoch {
		return cached.target, nil
	}
	target, err := s.controller.CatchAll(ctx)
	if err != nil {
		return "", err
	}
	s.catchAllMu.Lock()
	defer s.catchAllMu.Unlock()
	if !s.catchAll.read || epoch >= s.catchAll.epoch {
		s.catchAll = epochTarget{epoch: epoch, target: target, read: true}
	}
	return target, nil
}

// TestDelay measures every node of group, those of the groups inside it
// too. The results show up in the next View, one node after the other as they
// answer.
// A node that has not answered within timeout counts as down.
func (s *ProxyService) TestDelay(ctx context.Context, group string, testURL string, timeout time.Duration) error {
	snapshot, err := s.controller.Snapshot(ctx)
	if err != nil {
		return err
	}
	return s.testNodes(ctx, leafNodes(snapshot, []string{group}), resolveTestURL(testURL), timeout)
}

// TestNode measures a single proxy node against testURL and returns its delay
// in milliseconds (0 when timed out or unreachable): the best one when several
// providers supply a node of that name.
func (s *ProxyService) TestNode(ctx context.Context, node string, testURL string, timeout time.Duration) (int, error) {
	snapshot, err := s.controller.Snapshot(ctx)
	if err != nil {
		return 0, err
	}
	best := 0
	for _, target := range targetsFor(snapshot, node) {
		delay, err := s.controller.TestProxyDelay(ctx, target, resolveTestURL(testURL), timeout)
		if err != nil {
			return 0, err
		}
		if best == 0 || delay > 0 && delay < best {
			best = delay
		}
	}
	return best, nil
}

// targetsFor names a node the way the core tests it: through each provider that
// supplies a node of that name, or by itself when it is the core's own proxy.
func targetsFor(snapshot model.Snapshot, name string) []model.ProxyTarget {
	providers := snapshot.ProviderNodes[name]
	if len(providers) == 0 {
		return []model.ProxyTarget{{Name: name}}
	}
	targets := make([]model.ProxyTarget, len(providers))
	for i, provider := range providers {
		targets[i] = model.ProxyTarget{Name: name, Provider: provider}
	}
	return targets
}

func resolveTestURL(testURL string) string {
	if testURL != "" {
		return testURL
	}
	return delayTestURL
}

// autoGroupTypes pick their node from delay tests.
var autoGroupTypes = []string{model.GroupURLTest, model.GroupFallback, model.GroupLoadBalance}

// TestAutoGroups measures the nodes of the groups that pick their node by
// delay, so that they pick from fresh results. Before any test such a group
// sits on its first option, which may not be a usable node. Without such
// groups it measures the first group, so its nodes show a delay.
func (s *ProxyService) TestAutoGroups(ctx context.Context, testURL string, timeout time.Duration) error {
	snapshot, err := s.controller.Snapshot(ctx)
	if err != nil {
		return err
	}
	var targets []string
	for _, g := range snapshot.Groups {
		if slices.Contains(autoGroupTypes, g.Type) {
			targets = append(targets, g.Name)
		}
	}
	if len(targets) == 0 && len(snapshot.Groups) > 0 {
		targets = []string{snapshot.Groups[0].Name}
	}
	return s.testNodes(ctx, leafNodes(snapshot, targets), resolveTestURL(testURL), timeout)
}

// testNodes measures nodes concurrently, at most delayTestWorkers at a time.
// A node that does not answer is a result, not a failure; only a request the
// core could not take is, and the first of those is returned with how many
// there were. Each target says how the core tests it: its own delay route, or
// its provider's healthcheck.
func (s *ProxyService) testNodes(ctx context.Context, targets []model.ProxyTarget, testURL string, timeout time.Duration) error {
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed int
		first  error
		slots  = make(chan struct{}, delayTestWorkers)
	)
	for _, target := range targets {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return ctx.Err()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if _, err := s.controller.TestProxyDelay(ctx, target, testURL, timeout); err != nil && ctx.Err() == nil {
				mu.Lock()
				defer mu.Unlock()
				failed++
				if first == nil {
					first = fmt.Errorf("test node %q (provider %q): %w", target.Name, target.Provider, err)
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if first != nil {
		return fmt.Errorf("%d of %d nodes could not be tested, first: %w", failed, len(targets), first)
	}
	return nil
}

// leafNodes lists the nodes behind groups, once each and in order: the
// options that are no group, following groups inside groups. Built-in
// outbounds and the account details providers list as nodes are no nodes to
// test: the latter never answer and would hold a test until its timeout. Each
// node carries its provider when the core's own proxies do not, which is what
// tells the delay test where to send it.
func leafNodes(snapshot model.Snapshot, groups []string) []model.ProxyTarget {
	byName := make(map[string]model.ProxyGroup, len(snapshot.Groups))
	for _, g := range snapshot.Groups {
		byName[g.Name] = g
	}
	var leaves []model.ProxyTarget
	seen := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		if g, isGroup := byName[name]; isGroup {
			for _, option := range g.Options {
				walk(option)
			}
			return
		}
		if name == "DIRECT" || name == "REJECT" || isPlanNote(name) {
			return
		}
		leaves = append(leaves, targetsFor(snapshot, name)...)
	}
	for _, name := range groups {
		walk(name)
	}
	return leaves
}

// Select makes group use proxy, then closes the connections group still
// sends another way: the core keeps an open connection on the proxy it began
// with, so without this a site already open would stay on the old proxy
// until it closed the connection itself.
func (s *ProxyService) Select(ctx context.Context, group string, proxy string) error {
	if err := s.controller.SelectProxy(ctx, group, proxy); err != nil {
		return err
	}
	return s.closeLeftBehind(ctx, group, proxy)
}

// Reset clears a manual pin on a URLTest or Fallback group so it resumes
// automatic selection, then closes connections left on the old node. A group
// the core no longer lists has no connections to move.
func (s *ProxyService) Reset(ctx context.Context, group string) error {
	if err := s.controller.ResetProxy(ctx, group); err != nil {
		return err
	}
	snapshot, err := s.controller.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("read the node the group uses after resetting (group=%q): %w", group, err)
	}
	var now string
	for _, g := range snapshot.Groups {
		if g.Name == group {
			now = g.Selected
			break
		}
	}
	if now == "" {
		return nil
	}
	return s.closeLeftBehind(ctx, group, now)
}

// closeLeftBehind closes the connections group still sends elsewhere than
// proxy, the node it uses now, using a bounded worker pool so many open
// connections do not stall a node switch.
func (s *ProxyService) closeLeftBehind(ctx context.Context, group string, proxy string) error {
	conns, err := s.controller.Connections(ctx)
	if err != nil {
		return fmt.Errorf("list the connections to move to the group's node (group=%q proxy=%q): %w", group, proxy, err)
	}
	ids := LeftBehind(conns, group, proxy)
	if len(ids) == 0 {
		return nil
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		errs  []error
		slots = make(chan struct{}, min(closeConnWorkers, len(ids)))
	)
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Add(1)
		connID := id
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if err := s.controller.CloseConnection(ctx, connID); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("close a connection left on the old proxy (group=%q id=%q): %w", group, connID, err))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// LeftBehind returns the IDs of the connections that pass through group but
// leave it for something other than proxy.
func LeftBehind(conns model.Connections, group string, proxy string) []string {
	var ids []string
	for _, conn := range conns.Active {
		i := slices.Index(conn.Chain, group)
		if i < 0 || i+1 >= len(conn.Chain) || conn.Chain[i+1] == proxy {
			continue
		}
		ids = append(ids, conn.ID)
	}
	return ids
}

// WatchTraffic calls handle for every traffic sample until ctx is done or
// the stream fails.
func (s *ProxyService) WatchTraffic(ctx context.Context, handle func(model.Traffic)) error {
	return s.controller.StreamTraffic(ctx, handle)
}

// FlushDNSCache clears the core's in-memory DNS cache.
func (s *ProxyService) FlushDNSCache(ctx context.Context) error {
	return s.controller.FlushDNSCache(ctx)
}
