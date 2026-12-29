#!/usr/bin/env python3
"""
前端 Vue 样式辅助检查及静态路由组件文件存在性核对，基于 webview/AGENTS.md。
仅检查、不修改文件；ERROR 返回 1，WARN 返回 0 并需人工确认。
用法（webview 目录）：python3 scripts/review-style.py
用法（仓库根目录）：python3 webview/scripts/review-style.py
"""

import argparse
import re
import sys
from html.parser import HTMLParser
from pathlib import Path
from collections import defaultdict

SRC_DIR = Path(__file__).parent.parent / "src"
SCAN_DIRS = [SRC_DIR]

RED    = "\033[31m"
YELLOW = "\033[33m"
GREEN  = "\033[32m"
CYAN   = "\033[36m"
BOLD   = "\033[1m"
RESET  = "\033[0m"

issues: list[tuple[str, int, str, str]] = []

def report(filepath: str, lineno: int, level: str, msg: str):
    issues.append((filepath, lineno, level, msg))

# ─── 工具函数 ────────

def get_template(content: str) -> str:
    m = re.search(r'<template>(.*)</template>', content, re.DOTALL)
    return m.group(1) if m else ""

def find_line(lines: list[str], text: str) -> int:
    for i, line in enumerate(lines, 1):
        if text in line:
            return i
    return 1

def has_toolbar(tmpl: str) -> bool:
    return bool(re.search(r'class="[^"]*\bpage-toolbar\b', tmpl))

def mobile_card_start(tmpl: str, offset: int = 0) -> int:
    match = re.search(r'\b(?:card-list-mobile|md:hidden space-y-3)\b', tmpl[offset:])
    return offset + match.start() if match else -1


def has_card_list(tmpl: str) -> bool:
    """判断是否是有移动端卡片列表的页面。"""
    pos = mobile_card_start(tmpl)
    if pos == -1:
        return False
    section = tmpl[pos:pos+500]
    return 'card-interactive' in section or 'rounded-xl border border-slate-200 bg-white p-4' in section

# ─── 检查函数 ────────

def check_toolbar_layout(filepath, lines, tmpl, tmpl_line0):
    """核对 page-toolbar 的桌面、移动双布局。"""
    if '<LogOutput' in tmpl and 'page-viewport' not in tmpl:
        report(filepath, tmpl_line0, "ERROR", "LogOutput 需要 page-viewport 限制滚动范围")
    if not has_toolbar(tmpl):
        return

    # 既有页面可能仍使用原生 Tailwind，先报告以便分片治理。
    # 文件管理器的操作区使用响应式按钮组，简洁工具栏则使用单行布局。
    if "action-group hidden md:flex" in tmpl and "action-group-sm md:hidden" in tmpl:
        return
    if 'class="title-group"' in tmpl and "flex items-center justify-between" in tmpl:
        return

    if "toolbar-desktop" not in tmpl and "hidden md:flex" not in tmpl:
        report(filepath, tmpl_line0, "WARN", "page-toolbar 缺少桌面布局")
    if "toolbar-mobile" not in tmpl and "flex md:hidden" not in tmpl and "block md:hidden" not in tmpl:
        report(filepath, tmpl_line0, "WARN", "page-toolbar 缺少移动端布局")


def check_toolbar_icon(filepath, lines, tmpl, tmpl_line0):
    """仅检查 page-icon 元素，避免将页面其他大图标误判为 toolbar 图标。"""
    if not has_toolbar(tmpl):
        return
    for match in re.finditer(r'<div\b[^>]*class="[^"]*\bpage-icon\b[^"]*"[^>]*>', tmpl):
        tag = match.group(0)
        if re.search(r'\b(?:w|h)-\d+\b|\brounded-xl\b', tag):
            line = tmpl_line0 + tmpl[:match.start()].count("\n")
            report(filepath, line, "WARN", "page-icon 不应覆盖公共尺寸或圆角")


def check_empty_state(filepath, lines, tmpl, tmpl_line0):
    """6.6 列表页空状态必须有主标题+副标题两行"""
    if not has_toolbar(tmpl):
        return
    tmpl_lines = tmpl.splitlines()
    i = 0
    while i < len(tmpl_lines):
        line = tmpl_lines[i]
        if 'py-20' not in line or 'spinner' in line:
            i += 1
            continue
        depth, block_lines, j = 0, [], i
        while j < len(tmpl_lines):
            bl = tmpl_lines[j]
            block_lines.append(bl)
            depth += bl.count('<div') - bl.count('</div')
            if j > i and depth <= 0:
                break
            j += 1
        block = '\n'.join(block_lines)
        if 'spinner' in block or '未找到' in block or '详情' in block:
            i = j + 1
            continue
        p_count = len(re.findall(r'<p\b', block))
        if p_count < 2:
            report(filepath, tmpl_line0 + i, "WARN",
                   f"空状态只有 {p_count} 行文字，应有主标题+副标题两行")
        i = j + 1


def check_mobile_card_container(filepath, lines, tmpl, tmpl_line0):
    """6.7 移动端卡片容器必须有 p-4"""
    for m in re.finditer(r'class="([^"]*md:hidden[^"]*space-y-3[^"]*)"', tmpl):
        cls = m.group(1)
        after = tmpl[m.end():m.end() + 400]
        if 'rounded-xl border border-slate-200 bg-white p-4' not in after:
            continue
        if 'p-4' not in cls.split():
            lineno = tmpl_line0 + tmpl[:m.start()].count('\n')
            report(filepath, lineno, "ERROR",
                   f"移动端卡片容器缺少 p-4: class=\"{cls[:80]}\"")


def check_mobile_card_hover(filepath, lines, tmpl, tmpl_line0):
    """6.7 移动端卡片应有 transition-all hover:shadow-sm"""
    if not has_card_list(tmpl):
        return
    mobile_start = mobile_card_start(tmpl)
    base_lineno = tmpl_line0 + tmpl[:mobile_start].count('\n')
    for i, line in enumerate(tmpl[mobile_start:].splitlines()):
        stripped = line.strip()
        if 'rounded-xl border border-slate-200 bg-white p-4' in stripped:
            if 'hover:shadow-sm' not in stripped:
                report(filepath, base_lineno + i + 1, "WARN",
                       f"移动端卡片缺少 hover:shadow-sm: {stripped[:80]}")
            if 'transition-all' not in stripped:
                report(filepath, base_lineno + i + 1, "WARN",
                       f"移动端卡片缺少 transition-all: {stripped[:80]}")


def check_mobile_card_top(filepath, lines, tmpl, tmpl_line0):
    """
    6.7 移动端卡片顶部：
    - 图标 flex-shrink-0，w-10 h-10 rounded-lg
    - 文字容器 min-w-0
    - 主名称 truncate block（不得用额外 flex 包裹）
    - 副信息 truncate block mt-0.5
    """
    if not has_card_list(tmpl):
        return
    mobile_start = mobile_card_start(tmpl)
    mobile_section = tmpl[mobile_start:]
    base_lineno = tmpl_line0 + tmpl[:mobile_start].count('\n')
    mobile_lines = mobile_section.splitlines()

    for i, line in enumerate(mobile_lines):
        stripped = line.strip()
        # 找卡片顶部容器（mb-3 且后面有 w-10 h-10 图标）
        if not ('mb-3' in stripped and 'flex' in stripped and stripped.startswith('<div')):
            continue
        if 'gap-3' not in stripped and 'justify-between' not in stripped:
            continue
        snippet = '\n'.join(mobile_lines[i:i+15])
        if 'w-10 h-10' not in snippet:
            continue

        lineno = base_lineno + i + 1

        # 图标 flex-shrink-0
        if 'flex-shrink-0' not in snippet:
            report(filepath, lineno, "WARN", "移动端卡片顶部图标缺少 flex-shrink-0")

        # 文字容器 min-w-0
        text_snippet = '\n'.join(mobile_lines[i+2:i+10])
        if 'min-w-0' not in text_snippet:
            report(filepath, lineno, "WARN", "移动端卡片顶部文字容器缺少 min-w-0")

        # 主名称 truncate block（不得用 flex 包裹）
        for nl in mobile_lines[i:i+10]:
            if 'font-medium' in nl and 'text-slate-800' in nl:
                if 'truncate' not in nl:
                    report(filepath, lineno, "WARN",
                           f"移动端卡片主名称缺少 truncate: {nl.strip()[:80]}")
                # 检查是否被 flex 包裹（主名称行本身不应有 flex）
                if 'flex items-center' in nl and 'gap-2' in nl:
                    report(filepath, lineno, "WARN",
                           f"移动端卡片主名称不得用额外 flex 包裹: {nl.strip()[:80]}")
                break

        # 副信息 mt-0.5
        for nl in mobile_lines[i:i+10]:
            if 'text-xs text-slate-400' in nl and 'truncate block' in nl and 'mt-0.5' not in nl and 'font-semibold' not in nl:
                report(filepath, lineno, "WARN",
                       f"移动端卡片副信息缺少 mt-0.5: {nl.strip()[:80]}")
                break


def check_mobile_card_rows(filepath, lines, tmpl, tmpl_line0):
    """
    6.8 移动端卡片属性行：
    - 行间距统一 mb-3（不得用 mb-2）
    - badge/code(py-0.5/py-1) 行：items-start，标签 mt-0.5/mt-1
    - 纯文本值：text-slate-500（不得用 text-slate-600）
    - badge 形状：rounded 或 rounded-lg（不得用 rounded-full）
    """
    if not has_card_list(tmpl):
        return
    mobile_start = mobile_card_start(tmpl)
    mobile_end = len(tmpl)
    for marker in ['hidden md:block']:
        pos = tmpl.find(marker, mobile_start)
        if pos != -1 and pos < mobile_end:
            mobile_end = pos

    mobile_section = tmpl[mobile_start:mobile_end]
    base_lineno = tmpl_line0 + tmpl[:mobile_start].count('\n')
    mobile_lines = mobile_section.splitlines()

    for i, line in enumerate(mobile_lines):
        stripped = line.strip()
        if not (stripped.startswith('<div') and 'flex' in stripped and 'gap-2' in stripped):
            continue
        # 跳过操作按钮区、顶部区域、卡片容器
        if any(x in stripped for x in ['pt-2', 'border-t', 'gap-3', 'justify-between',
                                        'rounded-xl', 'space-y-3', 'justify-center']):
            continue
        if 'min-w-0' in stripped and 'flex-1' in stripped:
            continue
        indent = len(line) - len(line.lstrip())
        if indent < 12:
            continue

        lineno = base_lineno + i + 1

        # mb-3 检查
        if 'mb-3' not in stripped:
            report(filepath, lineno, "WARN",
                   f"移动端属性行缺少 mb-3: {stripped[:80]}")
            continue

        # 检查下一行值的类型
        next_lines = mobile_lines[i+1:i+4]
        for nl in next_lines:
            nls = nl.strip()
            if not nls or nls.startswith('<!--'):
                continue
            has_py05 = 'py-0.5' in nls
            has_py1 = bool(re.search(r'\bpy-1\b', nls))
            has_flex_wrap = 'flex-wrap' in nls
            needs_start = has_py05 or has_py1 or has_flex_wrap

            if needs_start and 'items-center' in stripped and 'items-start' not in stripped:
                report(filepath, lineno, "WARN",
                       f"属性行值为 badge/code，容器应用 items-start: {stripped[:80]}")

            # badge rounded-full 检查
            if (has_py05 or has_py1) and 'rounded-full' in nls and 'w-' not in nls:
                report(filepath, lineno + 1, "WARN",
                       f"属性行 badge 应用 rounded 或 rounded-lg，不得用 rounded-full: {nls[:80]}")

            # 纯文本值颜色检查
            if (not has_py05 and not has_py1 and not has_flex_wrap
                    and nls.startswith('<span') and 'text-slate-600' in nls
                    and 'font-medium' not in nls and 'px-' not in nls):
                report(filepath, lineno + 1, "WARN",
                       f"移动端属性行纯文本值应用 text-slate-500 而非 text-slate-600: {nls[:80]}")
            break


def check_table_first_col(filepath, lines, tmpl, tmpl_line0):
    """6.9 表格第一列布局"""
    desktop_start = tmpl.find('hidden md:block overflow-x-auto')
    if desktop_start == -1:
        return
    desktop_end = mobile_card_start(tmpl, desktop_start)
    if desktop_end == -1:
        desktop_end = len(tmpl)
    desktop_section = tmpl[desktop_start:desktop_end]
    base_lineno = tmpl_line0 + tmpl[:desktop_start].count('\n')

    for i, line in enumerate(desktop_section.splitlines()):
        stripped = line.strip()
        if not (stripped.startswith('<td') and 'px-4 py-3' in stripped and 'max-w-[280px]' in stripped):
            continue
        snippet = '\n'.join(desktop_section.splitlines()[i:i+12])
        if 'w-8 h-8' not in snippet:
            continue  # 不是有图标的第一列
        lineno = base_lineno + i + 1
        if 'min-w-0' not in snippet:
            report(filepath, lineno, "WARN", "表格第一列缺少 min-w-0")
        if 'flex-shrink-0' not in snippet:
            report(filepath, lineno, "WARN", "表格第一列图标缺少 flex-shrink-0")
        if 'truncate block' not in snippet:
            report(filepath, lineno, "WARN", "表格第一列主名称缺少 truncate block")


def check_table_icon_size(filepath, lines, tmpl, tmpl_line0):
    """6.9 桌面端表格图标应为 w-8 h-8，移动端卡片图标应为 w-10 h-10"""
    desktop_start = tmpl.find('hidden md:block overflow-x-auto')
    if desktop_start != -1:
        desktop_end = mobile_card_start(tmpl, desktop_start)
        if desktop_end == -1:
            desktop_end = len(tmpl)
        desktop_section = tmpl[desktop_start:desktop_end]
        base_lineno = tmpl_line0 + tmpl[:desktop_start].count('\n')
        for i, line in enumerate(desktop_section.splitlines()):
            stripped = line.strip()
            if not (stripped.startswith('<div') and 'rounded-lg' in stripped
                    and 'flex items-center justify-center' in stripped and 'flex-shrink-0' in stripped):
                continue
            w_m = re.search(r'\bw-(\d+)\b', stripped)
            h_m = re.search(r'\bh-(\d+)\b', stripped)
            if w_m and h_m and (w_m.group(1) != '8' or h_m.group(1) != '8'):
                report(filepath, base_lineno + i + 1, "WARN",
                       f"桌面端表格图标应为 w-8 h-8，当前为 w-{w_m.group(1)} h-{h_m.group(1)}")

    mobile_start = mobile_card_start(tmpl)
    if mobile_start != -1 and has_card_list(tmpl):
        mobile_section = tmpl[mobile_start:]
        base_lineno = tmpl_line0 + tmpl[:mobile_start].count('\n')
        for i, line in enumerate(mobile_section.splitlines()):
            stripped = line.strip()
            if not (stripped.startswith('<div') and 'rounded-lg' in stripped
                    and 'flex items-center justify-center' in stripped and 'flex-shrink-0' in stripped):
                continue
            w_m = re.search(r'\bw-(\d+)\b', stripped)
            h_m = re.search(r'\bh-(\d+)\b', stripped)
            if w_m and h_m and (w_m.group(1) != '10' or h_m.group(1) != '10'):
                report(filepath, base_lineno + i + 1, "WARN",
                       f"移动端卡片图标应为 w-10 h-10，当前为 w-{w_m.group(1)} h-{h_m.group(1)}")


def check_table_text_colors(filepath, lines, tmpl, tmpl_line0):
    """6.9 桌面端表格时间列/普通列应用 text-slate-600，不得用 text-slate-500"""
    desktop_start = tmpl.find('hidden md:block overflow-x-auto')
    if desktop_start == -1:
        return
    desktop_end = mobile_card_start(tmpl, desktop_start)
    if desktop_end == -1:
        desktop_end = len(tmpl)
    desktop_section = tmpl[desktop_start:desktop_end]
    base_lineno = tmpl_line0 + tmpl[:desktop_start].count('\n')

    for i, line in enumerate(desktop_section.splitlines()):
        stripped = line.strip()
        if not stripped.startswith('<td'):
            continue
        # 时间列（whitespace-nowrap）
        if 'whitespace-nowrap' in stripped and 'text-slate-500' in stripped:
            report(filepath, base_lineno + i + 1, "WARN",
                   f"桌面端时间列应用 text-slate-600 而非 text-slate-500: {stripped[:80]}")
        # 普通数据列（text-sm text-slate-500）
        if 'text-sm text-slate-500' in stripped:
            report(filepath, base_lineno + i + 1, "WARN",
                   f"桌面端数据列应用 text-slate-600 而非 text-slate-500: {stripped[:80]}")


def check_desktop_action_gap(filepath, lines, tmpl, tmpl_line0):
    """6.9 桌面端操作按钮列 gap 必须是 gap-1"""
    for i, line in enumerate(lines, 1):
        if 'flex justify-end items-center' in line:
            gap_m = re.search(r'gap-([\d.]+)', line)
            if gap_m and gap_m.group(1) != '1':
                report(filepath, i, "WARN",
                       f"桌面端操作按钮列 gap 应为 gap-1，当前为 gap-{gap_m.group(1)}")


def check_mobile_action_gap(filepath, lines, tmpl, tmpl_line0):
    """6.10 移动端操作按钮区 gap 必须是 gap-1.5"""
    for i, line in enumerate(lines, 1):
        if 'flex flex-wrap' in line and 'pt-2' in line and 'border-t' in line:
            if 'gap-1.5' not in line:
                gap_m = re.search(r'gap-[\d.]+', line)
                gap_val = gap_m.group(0) if gap_m else '无 gap'
                report(filepath, i, "WARN",
                       f"移动端操作按钮区 gap 应为 gap-1.5，当前为 {gap_val}")


def check_action_buttons(filepath, lines, tmpl, tmpl_line0):
    """检查按钮基类与语义变体，保留标签、菜单等专用控件。"""
    parser = FormTemplateParser()
    parser.feed(tmpl)
    bases = {'btn', 'btn-icon', 'btn-icon-sm'}
    colors = {'primary', 'slate', 'blue', 'indigo', 'violet', 'cyan', 'teal', 'emerald', 'amber', 'rose', 'red'}
    icon_colors = {f'btn-icon-{color}' for color in colors}

    def walk(node):
        attrs = node['attrs']
        static = set((attrs.get('class') or '').split())
        binding = attrs.get(':class') or attrs.get('v-bind:class') or ''
        tokens = static | set(re.findall(r'[\w-]+', binding))
        base = bases & tokens
        line = tmpl_line0 + node['line'] - 1
        if len(base) > 1:
            report(filepath, line, "WARN", "同一按钮只应使用一种标准基类")
        if ('btn-icon' in base) != bool(icon_colors & tokens):
            report(filepath, line, "WARN", "btn-icon 基类应与 btn-icon-{color} 语义类一起使用")
        if {'btn-sm', 'btn-square'} & tokens and 'btn' not in base:
            report(filepath, line, "WARN", "btn-sm 与 btn-square 必须搭配 btn 基类")
        if base and any('cursor-not-allowed' in token for token in static | set(binding.split())):
            report(filepath, line, "WARN", "标准按钮应由 disabled 属性统一呈现禁用样式")
        for child in node['children']:
            walk(child)

    walk(parser.root)


def check_desktop_badge_shape(filepath, lines, tmpl, tmpl_line0):
    """桌面端表格状态列 badge 不得用 rounded-full（应用 rounded 或 rounded-lg）"""
    desktop_start = tmpl.find('hidden md:block overflow-x-auto')
    if desktop_start == -1:
        return
    desktop_end = mobile_card_start(tmpl, desktop_start)
    if desktop_end == -1:
        desktop_end = len(tmpl)
    desktop_section = tmpl[desktop_start:desktop_end]
    base_lineno = tmpl_line0 + tmpl[:desktop_start].count('\n')

    for i, line in enumerate(desktop_section.splitlines()):
        stripped = line.strip()
        if ('rounded-full' in stripped and ('py-0.5' in stripped or re.search(r'\bpy-1\b', stripped))
                and 'px-2' in stripped and 'w-' not in stripped):
            report(filepath, base_lineno + i + 1, "WARN",
                   f"桌面端 badge 应用 rounded 或 rounded-lg，不得用 rounded-full: {stripped[:80]}")


def check_h_tags_in_mobile(filepath, lines, tmpl, tmpl_line0):
    """移动端卡片内不应使用 h2-h6 标签"""
    parser = FormTemplateParser()
    parser.feed(tmpl)

    def walk(node, in_mobile=False):
        classes = set((node['attrs'].get('class') or '').split())
        in_mobile = in_mobile or {'md:hidden', 'space-y-3'} <= classes
        if in_mobile and node['tag'] in {'h2', 'h3', 'h4', 'h5', 'h6'}:
            lineno = tmpl_line0 + node['line'] - 1
            report(filepath, lineno, "WARN",
                   f"移动端卡片内不应使用 h2-h6 标签: {lines[lineno - 1].strip()[:60]}")
        for child in node['children']:
            walk(child, in_mobile)

    walk(parser.root)


# 6.9.1 状态关键词
_STATE_POSITIVE = re.compile(r'\b(running|ready|active|enabled|healthy)\b', re.I)
_STATE_NEGATIVE = re.compile(r'\b(stopped|down|error|failed|unhealthy|exited)\b', re.I)
_STATE_WARNING  = re.compile(r'\b(drain|paused|warning|degraded|pending)\b', re.I)

# 状态值用 badge 背景色（bg-xxx-100/50 + text-xxx-700）的模式
_BADGE_BG = re.compile(r'bg-(?:emerald|green|red|rose|amber|yellow|orange|slate|gray)-(?:50|100)')


def check_status_uses_text_color(filepath, lines, tmpl, tmpl_line0):
    """
    6.9.1 状态值应优先用文字颜色区分，不应用 badge 背景色。
    检测：:class 绑定中同时出现状态关键词 + badge 背景色（bg-xxx-100/50）
    仅检查 :class=（动态绑定），排除 v-if/v-show 条件判断行。
    """
    for i, line in enumerate(lines, 1):
        stripped = line.strip()
        # 跳过注释
        if stripped.startswith('//') or stripped.startswith('*') or stripped.startswith('<!--'):
            continue
        # 只检查动态 :class 绑定（排除静态 class= 和 v-if 条件行）
        if ':class=' not in stripped:
            continue
        # 跳过按钮（v-if 条件判断中含状态关键词）
        if stripped.startswith('<button') or 'btn-icon' in stripped or 'hover:bg-' in stripped:
            continue
        # 跳过图标容器（bg-xxx-400 是图标背景）
        if re.search(r'bg-\w+-400', stripped):
            continue
        # 跳过空状态图标容器
        if 'justify-center' in stripped and re.search(r'\bw-20\b', stripped):
            continue
        # 跳过图标容器（w-8/w-10 + justify-center）
        if re.search(r'\bw-(?:8|9|10)\b', stripped) and 'justify-center' in stripped:
            continue
        # 跳过非状态通用函数命名
        if 'getState(' in stripped:
            continue

        has_state = (_STATE_POSITIVE.search(stripped) or
                     _STATE_NEGATIVE.search(stripped) or
                     _STATE_WARNING.search(stripped))
        has_badge_bg = _BADGE_BG.search(stripped)

        if has_state and has_badge_bg:
            report(filepath, i, "WARN",
                   f"状态值应用文字颜色（text-xxx-600 font-medium）而非 badge 背景色: {stripped[:100]}")


def check_status_text_color_values(filepath, lines, tmpl, tmpl_line0):
    """
    6.9.1 状态文字颜色值规范：
    - 正常/运行/就绪 → text-emerald-600 font-medium
    - 异常/停止/下线 → text-red-500 font-medium（注意是 red-500 不是 red-600）
    - 警告/排空/暂停 → text-amber-600 font-medium
    检测：:class 动态绑定中用了文字颜色表示状态但颜色值不符合规范
    """
    for i, line in enumerate(lines, 1):
        stripped = line.strip()
        if stripped.startswith('//') or stripped.startswith('*') or stripped.startswith('<!--'):
            continue
        # 只检查动态 :class 绑定
        if ':class=' not in stripped:
            continue
        # 跳过按钮行（v-if 条件中含状态关键词）
        if stripped.startswith('<button') or 'btn-icon' in stripped:
            continue
        # 只检查含状态关键词的行
        if not (_STATE_POSITIVE.search(stripped) or _STATE_NEGATIVE.search(stripped) or _STATE_WARNING.search(stripped)):
            continue
        # 跳过图标容器
        if re.search(r'\bw-(?:8|9|10)\b', stripped) and 'justify-center' in stripped:
            continue
        # 跳过 badge 背景（已由上一个检查处理）
        if _BADGE_BG.search(stripped):
            continue
        # 跳过 getStateClass 等函数调用
        if 'getStateClass' in stripped or 'getState(' in stripped:
            continue

        # 检查负向状态用了 red-600 而非 red-500
        if _STATE_NEGATIVE.search(stripped):
            if 'text-red-600' in stripped and 'font-medium' in stripped:
                report(filepath, i, "WARN",
                       f"负向状态（down/error/stopped）应用 text-red-500 而非 text-red-600: {stripped[:100]}")


def check_enum_badge_rounded(filepath, lines, tmpl, tmpl_line0):
    """
    6.9.2 枚举 badge（驱动、类型等）形状应用 rounded 或 rounded-lg，不得用 rounded-full。
    覆盖桌面端和移动端。
    """
    for i, line in enumerate(lines, 1):
        stripped = line.strip()
        if stripped.startswith('//') or stripped.startswith('*') or stripped.startswith('<!--'):
            continue
        # 含 rounded-full 且有 px-2 py-0.5（badge 特征）且无 w-（排除圆形图标容器）
        if ('rounded-full' in stripped
                and 'px-2' in stripped
                and ('py-0.5' in stripped or re.search(r'\bpy-1\b', stripped))
                and not re.search(r'\bw-\d+\b', stripped)):
            report(filepath, i, "WARN",
                   f"badge 应用 rounded 或 rounded-lg，不得用 rounded-full: {stripped[:100]}")


def check_checkbox_with_description(filepath, lines, tmpl, tmpl_line0):
    """
    1.11 Checkbox 仅用于多选列表或无描述的简单开关；带描述的单一功能开关必须使用 <ToggleCard>。
    判定：包裹 checkbox 的 <label class="check-label"> 之后紧跟一段 text-slate-400 的描述 <p>。
    """
    tl = tmpl.splitlines()
    for i, line in enumerate(tl, 1):
        if '<label' not in line or 'check-label' not in line:
            continue
        end = i - 1
        while end < len(tl) and '</label>' not in tl[end]:
            end += 1
        if 'type="checkbox"' not in '\n'.join(tl[i - 1:end + 1]):
            continue
        nxt = end + 1
        while nxt < len(tl) and not tl[nxt].strip():
            nxt += 1
        if nxt < len(tl) and re.match(r'<p\b[^>]*text-slate-400', tl[nxt].strip()):
            report(filepath, tmpl_line0 + i - 1, "WARN",
                   "带描述的 checkbox：若是单一功能开关应改用 <ToggleCard>（多选列表项可忽略）")


# ─── 主流程 ──────────

def check_redundant_component_classes(filepath, lines, tmpl, tmpl_line0):
    """已有组件类时，避免继续手写等价 Tailwind。"""
    patterns = [
        ("w-9 h-9 !px-0", "btn-square"),
        ("w-12 h-12 spinner mb-3", "spinner-lg"),
        ("w-8 h-8 spinner mr-2", "spinner-md"),
        ("text-lg font-semibold text-slate-800 truncate", "title-text"),
        ("hidden md:flex items-center justify-between", "toolbar-desktop"),
        ("flex md:hidden items-center justify-between", "toolbar-mobile"),
        ("flex items-center gap-3 min-w-0", "title-group"),
        ("flex items-center gap-2 min-w-0", "inline-info"),
        ("hidden md:flex items-center gap-2 flex-shrink-0", "action-group hidden md:flex"),
        ("flex items-center gap-2 flex-shrink-0", "action-group"),
        ("flex items-center gap-1 flex-shrink-0", "action-group-sm"),
        ("flex justify-end items-center gap-1", "table-actions"),
        ("bg-white rounded-xl shadow-lg border border-slate-200 overflow-hidden flex flex-col", "dropdown-panel"),
        ("h-9 pl-8 pr-3 text-xs border border-slate-200 rounded-lg", "page-search-input"),
        ("font-medium text-slate-800 text-sm truncate block", "item-title-sm"),
        ("font-medium text-slate-800 truncate block", "item-title"),
        ("text-xs text-slate-400 font-mono truncate block mt-0.5", "item-subtitle-mono"),
        ("text-xs text-slate-400 truncate block mt-0.5", "item-subtitle"),
        ("text-xs text-slate-400 flex-shrink-0 mt-0.5", "prop-label-start"),
        ("px-4 py-3 whitespace-nowrap text-sm text-slate-600", "td-text whitespace-nowrap"),
        ("px-4 py-3 text-sm text-slate-600", "td-text"),
        ("relative h-28 bg-slate-50 rounded-lg overflow-hidden", "monitor-chart-box"),
        ("inline-block text-xs px-2 py-0.5 rounded-lg font-mono break-all", "code-chip"),
        ("rounded-xl border border-slate-200 overflow-hidden", "panel-frame"),
        ("p-3 text-xs font-mono overflow-auto whitespace-pre-wrap break-all", "log-output overflow-auto"),
        ("text-sm text-slate-400 py-6 text-center bg-slate-50 rounded-xl", "empty-note"),
        ("bg-slate-50 rounded-xl p-4 md:p-5 border border-slate-200/60 relative overflow-hidden", "metric-card"),
        ("flex items-center justify-center py-10", "overview-loading"),
        ("flex items-center gap-3 py-6 px-4 rounded-xl bg-slate-50", "overview-unavailable"),
        ("grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4", "resource-service-summary"),
        ("bg-blue-50 text-blue-700 hover:bg-blue-100", "nav-link-active"),
        ("flex min-h-11 w-full cursor-pointer items-center gap-2 rounded-lg border border-slate-200 bg-slate-50", "form-disclosure"),
        ("flex w-full cursor-pointer items-center gap-2 rounded-lg border border-slate-200 bg-slate-50", "form-disclosure"),
        ("border-t border-slate-200 pt-6", "form-divider（用同级分隔线与父容器间距保持上下对称）"),
    ]
    if "/local/monitor/" in str(filepath) or str(filepath).endswith("/docker/container-stats.vue"):
        patterns.extend([
            ("flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-500", "monitor-card-icon"),
            ("mb-3 flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2", "monitor-card-header"),
            ("flex min-w-0 flex-1 basis-40 items-center gap-2", "monitor-card-heading"),
            ("truncate text-sm font-semibold text-slate-700", "monitor-card-title"),
            ("text-lg font-semibold tabular-nums", "monitor-card-value"),
            ("inline-flex flex-wrap items-center justify-end gap-1.5", "monitor-series"),
            ("h-1.5 w-1.5 shrink-0 rounded-full", "monitor-series-dot"),
        ])
    for i, line in enumerate(tmpl.splitlines(), 1):
        for pattern, cls in patterns:
            if pattern in line:
                report(filepath, tmpl_line0 + i - 1, "WARN", f"应使用 {cls}，避免手写等价 Tailwind")


def check_redundant_badge_classes(filepath, lines, tmpl, tmpl_line0):
    """已有 badge-sm/badge-xs 时，避免继续手写等价小号 badge。"""
    patterns = [
        ("inline-flex items-center px-2 py-0.5 rounded-lg text-xs font-medium", "badge-sm"),
        ("inline-flex items-center gap-1.5 px-2 py-0.5 rounded-lg text-xs font-medium", "badge-sm gap-1.5"),
        ("inline-flex items-center px-1.5 py-0.5 rounded-lg text-xs font-medium", "badge-xs"),
    ]
    for i, line in enumerate(tmpl.splitlines(), 1):
        for pattern, cls in patterns:
            if pattern in line:
                report(filepath, tmpl_line0 + i - 1, "WARN", f"小号 badge 应使用 {cls}，避免手写等价 Tailwind")


def check_code_editor_height(filepath, lines, tmpl, tmpl_line0):
    content = '\n'.join(lines)
    for match in re.finditer(r'<Codemirror\b[^>]*>', content, re.DOTALL):
        class_match = re.search(r'(?<![:\w-])class\s*=\s*"([^"]*)"', match.group())
        if not class_match:
            continue
        if re.search(r'(?:^|\s)(?:[\w-]+:)*(?:(?:min|max)-)?h-', class_match.group(1)):
            lineno = content[:match.start()].count('\n') + 1
            report(filepath, lineno, "ERROR",
                   "CodeMirror 包装层高度不生效：特殊高度使用 :style 的 height，默认高度由 CodeEditor 提供")


def check_form_label_hints(filepath, lines, tmpl, tmpl_line0):
    content = '\n'.join(lines)
    labels = re.finditer(
        r'<(?P<tag>label|p)\b[^>]*\bclass="[^"]*\bform-label\b[^"]*"[^>]*>'
        r'(?P<body>.*?)</(?P=tag)>', content, re.DOTALL)
    for label in labels:
        body = re.sub(r'<a\b[^>]*>.*?</a>|<button\b[^>]*>.*?</button>', '',
                      label.group('body'), flags=re.DOTALL)
        for key in re.findall(r"\$t\(\s*['\"]([^'\"]+)['\"]", body):
            if re.search(r'[（(](?:可选|选填|留空|优先于|与私钥|每行|八进制|KEY=VALUE|JSON[）)])', key) or key.startswith('每行 '):
                lineno = content[:label.start()].count('\n') + 1
                report(filepath, lineno, "ERROR",
                       "字段标题中的使用说明应移到控件下方，与已有 help 合并去重")
                break


class FormTemplateParser(HTMLParser):
    void_tags = {'area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input', 'link', 'meta', 'param', 'source', 'track', 'wbr'}

    def __init__(self):
        super().__init__()
        self.root = {'tag': '', 'attrs': {}, 'children': [], 'line': 1}
        self.stack = [self.root]

    def handle_starttag(self, tag, attrs):
        node = {'tag': tag, 'attrs': dict(attrs), 'children': [], 'line': self.getpos()[0]}
        self.stack[-1]['children'].append(node)
        if tag not in self.void_tags:
            self.stack.append(node)

    def handle_startendtag(self, tag, attrs):
        self.handle_starttag(tag, attrs)
        if tag not in self.void_tags:
            self.stack.pop()

    def handle_endtag(self, tag):
        for i in range(len(self.stack) - 1, 0, -1):
            if self.stack[i]['tag'] == tag:
                del self.stack[i:]
                break


def check_modal_footer_note(filepath, lines, tmpl, tmpl_line0):
    if 'footer-note' not in tmpl:
        return
    parser = FormTemplateParser()
    parser.feed(tmpl)
    note_slots = {'#footer-note', 'v-slot:footer-note'}
    action_slots = {'#footer-note-action', 'v-slot:footer-note-action'}
    controls = {'a', 'button', 'input', 'select', 'textarea', 'routerlink', 'router-link'}

    def walk(node, in_note=False):
        attrs = node['attrs']
        line = tmpl_line0 + node['line'] - 1
        if action_slots & attrs.keys():
            report(filepath, line, 'WARN', '弹窗提示信息位不得放操作；请将 #footer-note-action 中的操作移出提示位')
        if in_note and (node['tag'] in controls or attrs.get('role') in {'button', 'link'}
                        or any(name.split('.')[0] in {'@click', 'v-on:click'} for name in attrs)):
            report(filepath, line, 'WARN', '弹窗 #footer-note 仅用于说明，不得包含可交互操作')
        for child in node['children']:
            walk(child, in_note or bool(note_slots & attrs.keys()))

    walk(parser.root)


def check_form_help_layout(filepath, lines, tmpl, tmpl_line0):
    parser = FormTemplateParser()
    parser.feed(tmpl)
    controls = {'input', 'textarea', 'select', 'codemirror', 'combobox', 'containerselect', 'containerportselect', 'imageselect'}
    reported = set()

    def has_control(node):
        attrs = node['attrs']
        classes = (attrs.get('class') or '').split()
        model = any(name == 'v-model' or name.startswith('v-model:') or name in {':model-value', ':modelValue'} for name in attrs)
        field_value = {'detail-value', 'detail-value-mono'} & set(classes)
        return node['tag'] in controls or model or bool(field_value) or any(has_control(child) for child in node['children'])

    def has_field_title(node):
        return 'form-label' in (node['attrs'].get('class') or '').split() or any(has_field_title(child) for child in node['children'])

    def has_title(node):
        return node['tag'] in {'label', 'h2', 'h3', 'h4', 'h5', 'h6'} or has_field_title(node)

    def is_help(node):
        classes = node['attrs'].get('class', '').split()
        conditional = {'v-if', 'v-else', 'v-else-if', 'v-for'} & node['attrs'].keys()
        return node['tag'] == 'p' and {'text-xs', 'text-slate-400'} <= set(classes) and not conditional

    def helps(node):
        if is_help(node):
            return [node]
        return [help_node for child in node['children'] for help_node in helps(child)]

    def emit(node, level, message):
        line = tmpl_line0 + node['line'] - 1
        if (line, message) not in reported:
            report(filepath, line, level, message)
            reported.add((line, message))

    def walk(node):
        children = node['children']
        for i, child in enumerate(children):
            later_controls = any(has_control(sibling) for sibling in children[i + 1:])
            if is_help(child) and i > 0 and has_title(children[i - 1]) and later_controls:
                emit(child, 'ERROR', '字段说明应放在对应控件组下方，不应夹在标题与控件之间')
            elif not has_control(child) and has_field_title(child) and later_controls:
                for help_node in helps(child):
                    emit(help_node, 'ERROR', '字段说明应从标题区移到对应控件组下方')
            if is_help(child) and i + 1 < len(children) and is_help(children[i + 1]):
                emit(child, 'WARN', '同一字段连续多段 help，请确认是否应合并去重（独立业务警告可保留）')
            walk(child)

    walk(parser.root)


def check_dark_utility(filepath, lines, tmpl, tmpl_line0):
    """组件暗色样式由 dark.css 统一管理。"""
    for i, line in enumerate(tmpl.splitlines(), 1):
        if re.search(r"(?<![\w-])dark:[\w-]+", line) and not line.lstrip().startswith("<!--"):
            report(filepath, tmpl_line0 + i - 1, "ERROR", "组件模板禁止使用 dark: 工具类")


def check_shared_template_classes(filepath, lines, tmpl, tmpl_line0):
    """按元素和语义场景检查，避免仅因公共页面恰好使用同一颜色而告警。"""
    parser = FormTemplateParser()
    parser.feed(tmpl)
    fixed = {
        'table': {'w-full border-collapse': 'data-table'},
        'tr': {'bg-slate-100 border-b border-slate-200': 'data-table-heading',
               'hover:bg-slate-50 transition-colors': 'data-table-row'},
        'tbody': {'divide-y divide-slate-100': 'data-table-body'},
        'td': {'px-4 py-3 max-w-[280px]': 'td-resource'},
        'div': {'card-body md:hidden space-y-3': 'card-list-mobile',
                'card-table hidden md:block': 'card-table card-table-desktop'},
    }
    form = '/widget/' in filepath or '/views/system/config/' in filepath or filepath.endswith('/views/caddy/global.vue')

    def walk(node, in_empty=False, in_props=False, after_title=False):
        attrs = node['attrs']
        classes = set((attrs.get('class') or '').split())
        tag = node['tag']
        line = tmpl_line0 + node['line'] - 1
        for inline, shared in fixed.get(tag, {}).items():
            expected = set(inline.split())
            if (tag == 'table' and expected == classes) or (tag != 'table' and expected <= classes):
                report(filepath, line, 'WARN', f'应使用 {shared}，避免手写等价 Tailwind')
        if attrs.get('style'):
            report(filepath, line, 'ERROR', '静态内联 style 应移到样式表；运行时值才使用 :style')
        if classes & {'app-header', 'login-toolbar', 'login-card'} and 'translucent-surface' not in classes:
            report(filepath, line, 'ERROR', '工作台顶栏、登录工具条和登录卡片应复用 .translucent-surface')
        if 'login-submit-btn' in classes and not {'btn', 'btn-primary'} <= classes:
            report(filepath, line, 'ERROR', '.login-submit-btn 须与 .btn.btn-primary 一起使用')
        if 'login-alt-btn' in classes and 'btn' not in classes:
            report(filepath, line, 'ERROR', '.login-alt-btn 须与 .btn 一起使用')
        if 'login-input-frame' in classes and {'overflow-hidden', 'overflow-clip'} & classes:
            report(filepath, line, 'ERROR', '.login-input-frame 不得裁切输入框的焦点环')
        if 'login-runner-stage' in classes:
            for child in node['children']:
                if child['tag'] == 'canvas' and 'login-runner-canvas' not in (child['attrs'].get('class') or '').split():
                    report(filepath, line, 'ERROR', '跑酷画布应使用 .login-runner-canvas 保持宽高比')
        if form and {'grid', 'grid-cols-1'} <= classes and {'gap-3', 'gap-4'} & classes and {'sm:grid-cols-2', 'md:grid-cols-2'} & classes:
            if not filepath.endswith('/cert-detail-modal.vue'):
                report(filepath, line, 'WARN', '双列表单应使用 .form-grid 及对应断点变体')
        if in_empty and tag == 'p':
            if {'text-slate-600', 'font-medium'} <= classes and {'mb-1', 'mb-2'} & classes:
                report(filepath, line, 'WARN', '空状态标题应使用 .empty-state-title')
            if classes == {'text-sm', 'text-slate-400'}:
                report(filepath, line, 'WARN', '空状态说明应使用 .empty-state-description')
        if in_props and tag == 'span' and classes == {'text-xs', 'text-slate-400', 'flex-shrink-0'}:
            report(filepath, line, 'WARN', '移动卡片属性标签应使用 .prop-label')
        if after_title and tag == 'p' and classes in ({'text-xs', 'text-slate-500'}, {'text-xs', 'text-slate-500', 'truncate'}):
            report(filepath, line, 'WARN', '工具栏副标题应使用 .title-subtitle 或截断变体')
        previous_is_title = False
        for child in node['children']:
            walk(child, in_empty or 'empty-state' in classes, bool({'card-prop-row', 'card-prop-row-start'} & classes), previous_is_title)
            previous_is_title = child['tag'] in {'h1', 'h2'} and 'title-text' in (child['attrs'].get('class') or '').split()

    walk(parser.root)


def check_overview_stat_grid(filepath, lines, tmpl, tmpl_line0):
    """概览统计卡片使用统一响应式网格，宽屏最多四列。"""
    if Path(filepath).parent != SRC_DIR / "views" / "overview" / "widget":
        return
    parser = FormTemplateParser()
    parser.feed(tmpl)
    bound_class = re.compile(r"""(['"`])((?:\\.|(?!\1)[^\\])*)\1|[{,]\s*(grid)(?=\s*:)""", re.DOTALL)

    def walk(node, in_grid=False):
        attrs = node["attrs"]
        classes = set((attrs.get("class") or "").split())
        # 只提取绑定中写出的类名，不执行表达式。
        for attr in (":class", "v-bind:class"):
            for match in bound_class.finditer(attrs.get(attr) or ""):
                classes.update((match[2] or match[3] or "").split())
        line = tmpl_line0 + node["line"] - 1
        if "stat-card" in classes and not in_grid:
            report(filepath, line, "ERROR", "概览统计卡片须使用 .overview-stat-grid")
        if "overview-stat-grid" in classes:
            if any(re.search(r"(?:^|:)!?grid-cols-", token) for token in classes):
                report(filepath, line, "ERROR", ".overview-stat-grid 不得用 grid-cols-* 覆盖列数")
            in_grid = True
        elif any(re.search(r"(?:^|:)!?(?:inline-)?grid!?$", token) for token in classes):
            in_grid = False
        for child in node["children"]:
            walk(child, in_grid)

    walk(parser.root)


CHECKS = [
    check_dark_utility,
    check_shared_template_classes,
    check_overview_stat_grid,
    check_modal_footer_note,
    check_form_help_layout,
    check_form_label_hints,
    check_code_editor_height,
    check_toolbar_layout,
    check_toolbar_icon,
    check_empty_state,
    check_mobile_card_container,
    check_mobile_card_hover,
    check_mobile_card_top,
    check_mobile_card_rows,
    check_table_first_col,
    check_table_icon_size,
    check_table_text_colors,
    check_desktop_action_gap,
    check_mobile_action_gap,
    check_action_buttons,
    check_desktop_badge_shape,
    check_h_tags_in_mobile,
    # 6.9.1 状态文字颜色
    check_status_uses_text_color,
    check_status_text_color_values,
    # 6.9.2 枚举 badge 形状
    check_enum_badge_rounded,
    check_redundant_component_classes,
    check_redundant_badge_classes,
    # 1.11 Checkbox 与 Toggle 的使用边界
    check_checkbox_with_description,
]


def review_file(vue_file: Path):
    filepath = str(vue_file)
    content = vue_file.read_text(encoding='utf-8')
    lines = content.splitlines()
    tmpl = get_template(content)
    if not tmpl:
        return
    tmpl_line0 = find_line(lines, '<template>')
    for check in CHECKS:
        try:
            check(filepath, lines, tmpl, tmpl_line0)
        except Exception as e:
            report(filepath, 0, "ERROR", f"[脚本异常] {check.__name__}: {e}")


def collect_files() -> list[Path]:
    files: list[Path] = []
    for scan_dir in SCAN_DIRS:
        files.extend(scan_dir.rglob("*.vue"))
    return sorted(files)


def check_route_components():
    """确认路由中显式引用的页面文件均存在。"""
    route_file = SRC_DIR / "router" / "index.ts"
    content = route_file.read_text(encoding="utf-8")
    for match in re.finditer(r"import\(['\"]@/(views/[^'\"]+\.vue)['\"]\)", content):
        target = SRC_DIR / match.group(1)
        if not target.is_file():
            line = content[:match.start()].count("\n") + 1
            report(str(route_file), line, "ERROR", f"路由引用不存在的页面: {match.group(1)}")


def main():
    argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter).parse_args()
    issues.clear()
    if not SRC_DIR.is_dir():
        raise ValueError(f'扫描目录不存在：{SRC_DIR}')
    files = collect_files()
    if not files:
        raise ValueError('未找到 Vue 文件，未执行样式检查')
    check_route_components()
    print(f"{BOLD}{CYAN}=== 前端样式 Review ==={RESET}")
    print("扫描目录：" + ", ".join(str(p) for p in SCAN_DIRS))
    print(f"文件数量：{len(files)}\n")

    for f in files:
        review_file(f)

    if not issues:
        print(f"{GREEN}{BOLD}✓ 未发现问题！{RESET}")
        return 0

    by_file: dict[str, list] = defaultdict(list)
    for filepath, lineno, level, msg in issues:
        by_file[filepath].append((lineno, level, msg))

    error_count = sum(1 for _, _, l, _ in issues if l == "ERROR")
    warn_count  = sum(1 for _, _, l, _ in issues if l == "WARN")

    for filepath, file_issues in sorted(by_file.items()):
        try:
            rel = Path(filepath).relative_to(SRC_DIR.parent)
        except ValueError:
            rel = Path(filepath)
        print(f"\n{BOLD}{rel}{RESET}")
        for lineno, level, msg in sorted(file_issues, key=lambda x: x[0]):
            line_str = f":{lineno}" if lineno > 0 else ""
            if level == "ERROR":
                print(f"  {RED}[ERROR]{RESET}{line_str}  {msg}")
            else:
                print(f"  {YELLOW}[WARN]{RESET}{line_str}   {msg}")

    print(f"\n{BOLD}{'─'*60}{RESET}")
    print(f"共 {len(by_file)} 个文件有问题：{RED}{error_count} ERROR{RESET}，{YELLOW}{warn_count} WARN{RESET}")
    return 1 if error_count > 0 else 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError) as error:
        print(f'样式检查失败：{error}', file=sys.stderr)
        sys.exit(1)
