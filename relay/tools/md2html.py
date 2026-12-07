"""설명서 md → 더블클릭으로 읽는 html (이 설명서에 쓰인 문법만 지원)"""
import sys, html, re
src, dst = sys.argv[1], sys.argv[2]
lines = open(src, encoding='utf-8').read().split('\n')
out, inlist, incode = [], None, False
def inline(t):
    t = html.escape(t)
    t = re.sub(r'`([^`]+)`', r'<code>\1</code>', t)
    return re.sub(r'\*\*(.+?)\*\*', r'<b>\1</b>', t)
def close():
    global inlist
    if inlist: out.append(f'</{inlist}>'); inlist = None
for ln in lines:
    s = ln.strip()
    if s.startswith('```'):
        close(); out.append('</pre>' if incode else '<pre>'); incode = not incode; continue
    if incode: out.append(html.escape(s)); continue
    m = re.match(r'(#{1,3}) (.*)', s)
    if m: close(); n=len(m.group(1)); out.append(f'<h{n}>{inline(m.group(2))}</h{n}>'); continue
    m = re.match(r'(\d+)\. (.*)', ln) if not ln.startswith(' ') else None
    if m:
        if inlist != 'ol': close(); out.append('<ol>'); inlist = 'ol'
        out.append(f'<li>{inline(m.group(2))}'); continue
    m = re.match(r'\s*- (.*)', ln)
    if m:
        if ln.startswith(' ') and inlist == 'ol': out.append(f'<br>· {inline(m.group(1))}'); continue
        if ln.startswith(' ') and inlist == 'ul': out.append(f'<br>&nbsp;&nbsp;· {inline(m.group(1))}'); continue
        if inlist != 'ul': close(); out.append('<ul>'); inlist = 'ul'
        out.append(f'<li>{inline(m.group(1))}'); continue
    if not s: continue
    if ln.startswith(' ') and inlist: out.append(f'<br>{inline(s)}'); continue
    close(); out.append(f'<p>{inline(s)}</p>')
close()
title = re.sub(r'^# ', '', lines[0])
open(dst, 'w', encoding='utf-8').write(f'''<!doctype html><html lang="ko"><meta charset="utf-8"><title>{html.escape(title)}</title>
<style>body{{font:19px/1.7 "Malgun Gothic",sans-serif;max-width:820px;margin:32px auto;padding:0 20px;color:#222}}
h1{{font-size:30px}}h2{{margin-top:36px;border-bottom:2px solid #ddd;padding-bottom:4px}}code,pre{{background:#f3f3f3;border-radius:6px;padding:2px 6px}}pre{{padding:12px}}li{{margin:6px 0}}</style>
{chr(10).join(out)}</html>''')
