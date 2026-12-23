// Package id generates the platform's snowflake ids with the same epoch as every other
// service (2024-11-12 UTC), so ids from old and new gateways sort and decode alike.
package id

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/zeromicro/go-zero/core/logx"
)

// Epoch is the platform-wide snowflake epoch.
var Epoch = time.Date(2024, time.November, 12, 0, 0, 0, 0, time.UTC)

// DefaultNode is the legacy gateway's node id (NODE_ID_GAME_VENDOR_GATEWAY).
const DefaultNode = 5

type Generator struct{ node *snowflake.Node }

// New builds a generator for the given node (0..1023).
func New(nodeID int64) (*Generator, error) {
	snowflake.Epoch = Epoch.UnixMilli() // package-level in bwmarrin/snowflake; same value everywhere
	n, err := snowflake.NewNode(nodeID)
	if err != nil {
		return nil, fmt.Errorf("snowflake node %d: %w", nodeID, err)
	}
	return &Generator{node: n}, nil
}

// FromEnv reads SNOWFLAKE_NODE_ID. ponytail: when unset it uses the legacy default 5, which would
// collide with a legacy gateway running at the same time, so it warns; set a unique id per instance.
func FromEnv() (*Generator, error) {
	raw := strings.TrimSpace(os.Getenv("SNOWFLAKE_NODE_ID"))
	if raw == "" {
		logx.Infof("SNOWFLAKE_NODE_ID not set, using %d; set a unique value when running beside the legacy gateway", DefaultNode)
		return New(DefaultNode)
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid SNOWFLAKE_NODE_ID=%q: %w", raw, err)
	}
	return New(n)
}

// String returns a new id as a decimal string (what the order records store).
func (g *Generator) String() string { return g.node.Generate().String() }

// Time recovers the creation time of an id.
func Time(id int64) time.Time {
	return time.UnixMilli((id >> (snowflake.NodeBits + snowflake.StepBits)) + Epoch.UnixMilli())
}
