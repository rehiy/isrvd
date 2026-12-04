#!/usr/bin/env python3
"""Check production Go package boundaries using the import graph selected by go list."""

import subprocess
import sys
from collections import deque
from pathlib import Path


ROOT = Path(__file__).resolve().parent.parent
GIN = 'github.com/gin-gonic/gin'
CLUSTER = 'isrvd/server/cluster'
CLUSTER_IMPORTS = {
    f'{CLUSTER}/gateway': (f'{CLUSTER}/node', f'{CLUSTER}/tunnel'),
    f'{CLUSTER}/node': (f'{CLUSTER}/tunnel',),
    f'{CLUSTER}/agent': (f'{CLUSTER}/tunnel',),
    f'{CLUSTER}/tunnel': (),
}
SERVER_CMD = 'isrvd/server/cmd/server'
HTTP_ADAPTERS = ('isrvd/server/app', f'{CLUSTER}/gateway', SERVER_CMD)
OPENAPI = 'isrvd/server/openapi'
OPENAPI_GEN = 'isrvd/server/cmd/openapi-gen'


def within(path: str, root: str) -> bool:
    return path == root or path.startswith(root + '/')


def forbidden_path(graph, root, forbidden, *, follow=lambda _: True):
    queue = deque([(root,)])
    seen = {root}
    while queue:
        chain = queue.popleft()
        for imported in graph.get(chain[-1], ()):
            if forbidden(imported):
                return ' -> '.join((*chain, imported))
            if imported not in seen and follow(imported):
                seen.add(imported)
                queue.append((*chain, imported))
    return None


def violations(graph):
    for root in sorted(graph):
        if not within(root, CLUSTER):
            for imported in graph[root]:
                if within(imported, CLUSTER) and (root != SERVER_CMD or imported != CLUSTER):
                    yield f'{root} -> {imported}'
        elif root in CLUSTER_IMPORTS:
            for imported in graph[root]:
                if within(imported, CLUSTER) and imported not in CLUSTER_IMPORTS[root]:
                    yield f'{root} -> {imported}'
        if within(root, 'isrvd/pkgs'):
            yield forbidden_path(graph, root, lambda p: within(p, 'isrvd/server'))
        if within(root, 'isrvd/server/service') or within(root, f'{CLUSTER}/node'):
            yield forbidden_path(graph, root, lambda p: any(within(p, a) for a in HTTP_ADAPTERS))
            # Existing third-party SDKs (e.g. libgo/websocket) use Gin internally.
            yield forbidden_path(graph, root, lambda p: within(p, GIN), follow=lambda p: within(p, 'isrvd'))
        if within(root, 'isrvd/server/i18n'):
            yield forbidden_path(graph, root, lambda p: within(p, GIN))
        if within(root, OPENAPI) or within(root, OPENAPI_GEN):
            allowed = (OPENAPI, OPENAPI_GEN) if within(root, OPENAPI_GEN) else (OPENAPI,)
            yield forbidden_path(graph, root, lambda p: within(p, 'isrvd') and not any(within(p, a) for a in allowed))


def main() -> int:
    try:
        output = subprocess.check_output([
            'go', 'list', '-deps', '-f', '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}',
            './pkgs/...', './server/...',
        ], cwd=ROOT, text=True)
    except (OSError, subprocess.CalledProcessError) as error:
        print(f'无法读取 Go import 图：{error}', file=sys.stderr)
        return 1

    graph = dict((path, imports) for path, *imports in map(str.split, output.splitlines()))
    paths = [path for path in violations(graph) if path is not None]
    for path in paths:
        print(f'禁止的 Go 依赖：{path}', file=sys.stderr)
    return int(bool(paths))


if __name__ == '__main__':
    sys.exit(main())
