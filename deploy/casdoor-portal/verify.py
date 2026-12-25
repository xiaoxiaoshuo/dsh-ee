"""Check the two HTTPS reverse proxies anonymously. Do not follow or print any authorization URL."""
import argparse
import http.client
from http.cookies import SimpleCookie
import json
from urllib.parse import parse_qs, urlencode, urlsplit


def check(ok, reason):
    if not ok:
        raise ValueError(reason)


def origin(value):
    u = urlsplit(value)
    check(u.scheme == 'https' and u.hostname and not u.username and not u.password
          and u.path in ('', '/') and not u.query and not u.fragment,
          'use an HTTPS origin without credentials or a path')
    return 'https://' + u.netloc


def fetch(host, path, *, state=None):
    conn = http.client.HTTPSConnection(urlsplit(host).netloc, timeout=15)
    try:
        headers = {'User-Agent': 'dsh-ee-portal-check/1'}
        if state is not None:
            headers['Cookie'] = 'dsh_ee_oidc=' + state
        conn.request('GET', path, headers=headers)
        res = conn.getresponse()
        data = res.read(102400)
        return res.status, res.headers, data
    finally:
        conn.close()


def no_session(ee, state):
    # Use only a matching state and cookie from our own anonymous login start.
    path = '/api/auth/oidc/callback?' + urlencode({'error': 'login_required', 'state': state})
    status, headers, _ = fetch(ee, path, state=state)
    dest = urlsplit(headers.get('Location', ''))
    check(status == 302 and not dest.scheme and not dest.netloc and not dest.fragment
          and 'no-store' in headers.get('Cache-Control', '')
          and headers.get('Referrer-Policy') == 'no-referrer',
          'unexpected login recovery redirect')
    return dest.path, parse_qs(dest.query, keep_blank_values=True)


def smoke(cas, ee, org):
    check(org and all(c.isalnum() or c in '-_.' for c in org), 'invalid organization name')
    check(fetch(ee, '/readyz')[0] == 200, 'DSH-EE is not ready')
    status, _, body = fetch(ee, '/api/auth/methods')
    check(status == 200 and json.loads(body).get('oidc', {}).get('casdoorManaged') is True,
          'Casdoor employee login is not active')
    check(fetch(ee, '/api/auth/me')[0] == 401, 'expected anonymous DSH-EE user')
    print('PASS  DSH-EE readiness, managed OIDC and anonymous session')
    for path in ['/staff', '/apps']:
        status, headers, _ = fetch(cas, path)
        dest = urlsplit(headers.get('Location', ''))
        args = parse_qs(dest.query)
        check(status == 302 and dest.scheme + '://' + dest.netloc == cas
              and dest.path == '/login/' + org and args.get('from') == ['/apps'],
              'unexpected employee landing for ' + path)
        if path == '/staff':
            check(args.get('silentSignin') == ['1'], 'employee session reuse not requested')
        check('no-store' in headers.get('Cache-Control', ''), 'cacheable employee redirect')
    check(fetch(cas, '/login/' + org)[0] == 200, 'employee login page unavailable')
    print('PASS  employee entry and anonymous app list')
    starts = []
    for path, mode in [('/sso/casdoor?silentSignin=1', ['none']),
                       ('/api/auth/oidc/start?next=%2Fapps', None),
                       ('/api/auth/oidc/start?next=%2Fdevice&use_session=1', ['none']),
                       ('/api/auth/oidc/start?next=%2Fdevice', None)]:
        status, headers, _ = fetch(ee, path)
        dest = urlsplit(headers.get('Location', ''))
        args = parse_qs(dest.query)
        check(status == 302 and dest.scheme + '://' + dest.netloc == cas
              and dest.path == '/login/oauth/authorize' and not dest.fragment,
              'unexpected OIDC endpoint')
        check(args.get('prompt') == mode, 'wrong interaction mode')
        check(args.get('redirect_uri') == [ee + '/api/auth/oidc/callback']
              and args.get('response_type') == ['code']
              and args.get('code_challenge_method') == ['S256'], 'unexpected OIDC configuration')
        if mode:
            check('no-store' in headers.get('Cache-Control', ''), 'cacheable portal redirect')
        if 'next=%2Fdevice' in path:
            check('no-store' in headers.get('Cache-Control', ''), 'cacheable device redirect')
            check('no-referrer' in headers.get('Referrer-Policy', ''), 'missing device referrer policy')
        jar = SimpleCookie()
        for item in headers.get_all('Set-Cookie', []):
            jar.load(item)
        cookie = jar.get('dsh_ee_oidc')
        check(cookie and cookie['secure'] and cookie['httponly']
              and cookie['path'] == '/api/auth/oidc' and args.get('state') == [cookie.value],
              'missing or mismatched OIDC cookie')
        starts.append(args)
        if mode and path.startswith('/api/'):
            check(no_session(ee, cookie.value) == ('/api/auth/oidc/start', {'next': ['/device']}),
                  'missing interactive device sign-in after login_required')
        elif 'next=%2Fdevice' in path:
            back, result = no_session(ee, cookie.value)
            check(back == '/login' and result.get('next') == ['/device'] and result.get('oidc_error'),
                  'interactive sign-in must stop and preserve the device page on error')
    for key in ['response_type', 'scope', 'redirect_uri', 'client_id']:
        check(starts[0].get(key) and all(x.get(key) == starts[0][key] for x in starts),
              'unexpected difference in ' + key)
    for key in ['state', 'nonce', 'code_challenge']:
        check(all(len(x.get(key, [])) == 1 for x in starts)
              and len({x[key][0] for x in starts}) == len(starts),
              'expected independent ' + key)
    print('PASS  portal, direct and device sign-in, redirect, PKCE and session binding')
    print('PASS  missing employee session leads to interactive sign-in once')
    print('Browser checks still required for employee identity, authorization and account reuse.')


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--casdoor', required=True)
    parser.add_argument('--dsh-ee', required=True)
    parser.add_argument('--org', required=True)
    opts = parser.parse_args()
    try:
        smoke(origin(opts.casdoor), origin(opts.dsh_ee), opts.org)
    except (OSError, ValueError, http.client.HTTPException, AttributeError) as exc:
        raise SystemExit('FAIL  ' + (str(exc) if type(exc) is ValueError else type(exc).__name__)) from None
