package macos

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

const ompModelCacheTTL = 5 * time.Minute

type OMPModelCatalog struct {
	mu         sync.Mutex
	binary     string
	models     []string
	expiry     time.Time
	refreshing bool
}

// Snapshot triggers an asynchronous refresh and returns the last successful catalog.
// A nil snapshot means a catalog has yet to be published.
func (c *OMPModelCatalog) Snapshot() *[]string {
	bin, _ := FindCLIPath("omp")
	c.mu.Lock()
	defer c.mu.Unlock()
	if bin != c.binary {
		c.binary, c.expiry = bin, time.Time{}
		c.models = nil
		if bin == "" {
			c.models = []string{}
		}
	}
	if bin != "" && !c.refreshing && time.Now().After(c.expiry) {
		c.refreshing = true
		go c.refresh(bin)
	}
	if c.models == nil {
		return nil
	}
	models := slices.Clone(c.models)
	return &models
}

func (c *OMPModelCatalog) refresh(bin string) {
	models, err := loadOMPModels(bin)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshing = false
	if bin != c.binary {
		return
	}
	c.expiry = time.Now().Add(ompModelCacheTTL)
	if err == nil {
		c.models = models
	}
}

func loadOMPModels(bin string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "models", "--json")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var catalog struct {
		Models []struct {
			ID       string `json:"id"`
			Provider string `json:"provider"`
			Selector string `json:"selector"`
		} `json:"models"`
	}
	if err := json.Unmarshal(out, &catalog); err != nil {
		return nil, err
	}
	if catalog.Models == nil {
		return nil, errors.New("missing OMP model catalog")
	}
	models := make([]string, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		selector := strings.TrimSpace(model.Selector)
		if selector == "" && model.Provider != "" && model.ID != "" {
			selector = model.Provider + "/" + model.ID
		}
		if selector != "" {
			models = append(models, selector)
		}
	}
	slices.Sort(models)
	return slices.Compact(models), nil
}
