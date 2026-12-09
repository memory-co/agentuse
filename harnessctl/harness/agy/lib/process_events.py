"""Best-effort presentation events for a single active run."""
from urllib.parse import urlsplit


OPTIONAL_EVENTS = frozenset(('log', 'pretty.trace', 'thinking.process'))
ACTION_LABELS = {
    'browse': 'Browsed the web',
    'command': 'Ran a command',
    'edit': 'Edited files',
    'read': 'Read files',
    'search': 'Searched',
    'tool': 'Used a tool',
}
TOOL_ACTIONS = {
    'bash': 'command', 'execute': 'command',
    'edit': 'edit', 'multiedit': 'edit', 'write': 'edit',
    'read': 'read', 'grep': 'search', 'glob': 'search', 'find': 'search',
    'websearch': 'browse', 'webfetch': 'browse', 'fetch': 'browse',
}


def first_text(*values):
    return next((value for value in values if isinstance(value, str) and value.strip()), '')


def web_links(values):
    links = []
    for value in values:
        if not isinstance(value, str) or len(value) > 512:
            continue
        try:
            url = urlsplit(value)
            valid = url.scheme in ('http', 'https') and url.hostname and not url.username and not url.password
        except ValueError:
            valid = False
        if valid and value not in links:
            links.append(value)
        if len(links) == 3:
            break
    return links


class ProcessTrace:
    def __init__(self, runtime):
        self.runtime = runtime
        self.run_id = None

    def active(self):
        run_id = self.runtime.active_run_id
        if not run_id:
            return False
        if run_id != self.run_id:
            self.run_id = run_id
            self.thoughts = {}
            self.tools = {}
            self.finished_tools = set()
        return True

    def emit(self, kind, data):
        try:
            self.runtime.emit(kind, data=data)
        except (OSError, ValueError, TypeError):
            pass

    def thinking(self, text, key=None, *, complete=False):
        if not isinstance(text, str) or not text or not self.active():
            return
        if key is not None:
            prior = self.thoughts.get(key, '')
            if prior is None:
                return
            if complete:
                self.thoughts[key] = None
                text = text[len(prior):] if text.startswith(prior) else ''
            else:
                self.thoughts[key] = prior + text
        # Small frames also preserve readable previews when text must be JSON-escaped.
        for offset in range(0, len(text), 512):
            self.emit('thinking.process', {'text': text[offset:offset + 512]})

    def remember_tool(self, key, name, args=None, *, action=None, title=None, links=()):
        if not isinstance(key, str) or not key or not self.active() or key in self.finished_tools:
            return
        args = args if isinstance(args, dict) else {}
        known = self.tools.get(key)
        if known is None and not name and not action and not title:
            return
        name = first_text(name)
        action = action or TOOL_ACTIONS.get(name.lower()) or (known[0] if known else 'tool')
        detail = first_text(title, args.get('description'), args.get('file_path'), args.get('path'),
                            args.get('command'), args.get('query'), args.get('url'),
                            known[1] if known else None, name, 'Tool')
        urls = web_links([*(known[2] if known else ()), *links, args.get('url')])
        self.tools[key] = (action, detail, urls)

    def finish_tool(self, key, *, failed=False):
        if not isinstance(key, str) or not self.active():
            return
        tool = self.tools.pop(key, None)
        if tool is None:
            return
        self.finished_tools.add(key)
        action, detail, links = tool
        detail = ' '.join(detail.split())[:240]
        if failed:
            detail += ' · Failed'
        data = dict(action_code=action, action=ACTION_LABELS[action], sub_action=detail)
        if links:
            data['links'] = links
        self.emit('pretty.trace', data)
