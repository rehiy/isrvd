package node

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/rehiy/libgo/strutil"

	"isrvd/pkgs/cstore"
	"isrvd/server/config"
)

// nodeListFile 是节点列表在数据目录中的文件名。
const nodeListFile = "node-list.yml"

// nodeStore 带互斥的类型化列表。持久化交给业务数据存储（config.OpenData），
// 与计划任务、SSH 主机一致：后端选择、原子写入与 etcd 同步都由 cstore 负责。
type nodeStore struct {
	mu    sync.RWMutex
	ts    *cstore.TypedStore[[]*Node]
	items []*Node
}

// newNodeStore 打开节点存储并加载已有节点。
func newNodeStore(root string) (*nodeStore, error) {
	ts, err := config.OpenDataAt[[]*Node](nodeListFile, root)
	if err != nil {
		return nil, err
	}
	// 启动加载没有请求上下文，仅在此生命周期根使用 Background。
	items, err := ts.Get(context.Background())
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(item *Node) bool { return item == nil })
	return &nodeStore{ts: ts, items: items}, nil
}

// list 返回全部条目副本
func (s *nodeStore) list() []*Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*Node, len(s.items))
	for i, item := range s.items {
		result[i] = cloneNode(item)
	}
	return result
}

// byID 按 ID 查找节点副本，不存在返回 nil。
func (s *nodeStore) byID(id string) *Node {
	return s.find(func(n *Node) bool {
		return n.ID == id
	})
}

// find 在锁内查找并返回节点副本。
func (s *nodeStore) find(match func(*Node) bool) *Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, n := range s.items {
		if match(n) {
			return cloneNode(n)
		}
	}
	return nil
}

// insert 为 item 生成唯一的节点 ID 并写入存储，成功后回填 item.ID。
func (s *nodeStore) insert(ctx context.Context, item *Node) error {
	var id string
	err := s.mutate(ctx, func(items []*Node) ([]*Node, error) {
		for range 16 {
			id = strutil.Rand(10)
			if slices.ContainsFunc(items, func(n *Node) bool { return n.ID == id }) {
				continue
			}
			next := cloneNode(item)
			next.ID = id
			return append(items, next), nil
		}
		return nil, errors.New("node: failed to generate a unique ID after 16 attempts")
	})
	if err != nil {
		return err
	}
	item.ID = id
	return nil
}

// update 在锁内读取-修改-写入；fn 返回错误则放弃修改
func (s *nodeStore) update(ctx context.Context, id string, fn func(*Node) error) (*Node, error) {
	var updated *Node
	err := s.mutate(ctx, func(items []*Node) ([]*Node, error) {
		i := slices.IndexFunc(items, func(item *Node) bool {
			return item.ID == id
		})
		if i < 0 {
			return nil, ErrNotFound
		}
		next := cloneNode(items[i])
		if err := fn(next); err != nil {
			return nil, err
		}
		items[i], updated = next, cloneNode(next)
		return items, nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// remove 删除节点并落盘，不存在时返回 ErrNotFound。
func (s *nodeStore) remove(ctx context.Context, id string) error {
	return s.mutate(ctx, func(items []*Node) ([]*Node, error) {
		i := slices.IndexFunc(items, func(item *Node) bool {
			return item.ID == id
		})
		if i < 0 {
			return nil, ErrNotFound
		}
		return slices.Delete(items, i, i+1), nil
	})
}

// mutate 在锁内基于当前列表的副本生成新列表并持久化；fn 返回错误则放弃修改
func (s *nodeStore) mutate(ctx context.Context, fn func(items []*Node) ([]*Node, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := fn(slices.Clone(s.items))
	if err != nil {
		return err
	}
	if err := s.ts.Set(ctx, items); err != nil {
		return err
	}
	s.items = items
	return nil
}

// ─── 辅助函数 ───

// cloneNode 复制节点及其端口转发规则。
func cloneNode(item *Node) *Node {
	c := *item
	c.PortMaps = slices.Clone(item.PortMaps)
	return &c
}
