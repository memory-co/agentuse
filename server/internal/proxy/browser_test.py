"""Run from TestBrowserBridge with Playwright and Chromium installed."""
import sys

from playwright.sync_api import sync_playwright

root = sys.argv[1]
launch = root.split('/proxy/')[0] + '/launch'
with sync_playwright() as pw:
    browser = pw.chromium.launch()
    page = browser.new_page()
    page.set_default_timeout(10000)
    with page.expect_request(lambda r: 'health=' in r.url):
        page.goto(launch)
    page.wait_for_url(root)
    assert page.evaluate('self.origin') == 'null'
    assert page.request.get(root + '?health=1', headers={'Origin': 'null'}).status == 403

    page.goto(launch + '?view=fetch')
    page.wait_for_url(root + '_agentuse_preview/app')
    frame = page.frame_locator('iframe')
    body = frame.locator('body[data-ready="true"]')
    assert body.evaluate('()=>self.origin') == 'null'
    assert body.evaluate("""async () => {
        const res = await fetch(location.href, {
            method: 'POST', headers: {'Content-Type':'application/json'},
            body: JSON.stringify({input:42})
        });
        if (res.status !== 202) return false;
        const {job} = await res.json();
        return (await (await fetch('?job=' + job)).json()).answer;
    }""") == 42
    for url in ['/api/', '../other', 'https://example.org/', '/proxy/other/',
                '%2e%2e/secret', '_agentuse_preview/session']:
        assert body.evaluate('(el,url)=>fetch(url).then(()=>false,()=>true)', url)
    page.context.clear_cookies()
    assert body.evaluate("()=>fetch('?health=1').then(r=>r.status)") == 401
    page.context.add_cookies([dict(name='agentuse-preview', value='invalid',
                                   url=root, httpOnly=True, sameSite='Lax')])
    assert body.evaluate("()=>fetch('?health=1').then(r=>r.status)") == 403
    browser.close()
