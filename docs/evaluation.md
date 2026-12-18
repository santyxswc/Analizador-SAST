# Evaluation

This document measures the precision and recall of `sink-php` on DVWA (Damn
Vulnerable Web Application), a public PHP application built to be vulnerable
for training.

What was measured:

* Precision: every finding of one scan was reviewed by hand against the DVWA
  code along its trace, and classified.
* Recall: for every DVWA module whose intended weakness falls under one of the
  seven rules, each of the low, medium and high levels was read to decide
  whether the weakness is present in that level's code, and whether the scan
  reported it.

| Item | Value |
|------|-------|
| Tool | `sink-php` at the commit after v0.2.0 that adds quoting context |
| Target | DVWA, upstream `master`, commit `5c41a21910ff71d9aabfa356193c2fb9af035661` (2026-12-11) |
| Date | 2026-12-18 |
| Command | `sink-php scan . --stats -o dvwa-eval.txt`, run from the DVWA root |
| Rules | the built-in pack: `php/sql-injection`, `php/reflected-xss`, `php/command-injection`, `php/file-inclusion`, `php/path-traversal`, `php/code-injection`, `php/unsafe-deserialization` |
| Sources | `$_GET`, `$_POST`, `$_REQUEST`, `$_COOKIE`; the request-controlled keys of `$_SERVER` (`HTTP_*`, `REQUEST_URI`, `PHP_SELF`, ...); `$_FILES[...]['name']`, `['type']` and `['full_path']`; `file_get_contents('php://input')` and `fopen('php://input')` |
| Scan statistics | 176 files, 13562 lines, 0 syntax errors, 364 functions lowered and analyzed, 0 opaque instructions, 0 not converged |

How findings were judged. Each finding is one (source, sink) pair. A finding
is a **TP** when an attacker who controls the source can cause the effect the
rule names at that sink. It is **true flow, low impact** when the data does
reach the sink unchanged but the effect is not a meaningful vulnerability (the
reason is given). It is an **FP** when the flow cannot be exploited. DVWA was
not run: every verdict comes from reading the code. Where a verdict depends on
runtime behaviour, the row says so.

Limits. This is one application of 176 files. It is small, and most of its
code is written to be vulnerable, which favours a high hit rate. Several
findings come in pairs that only differ by an OS branch (`ping` on Windows or
Unix) or a database branch (MySQL or SQLite); only one of each pair runs in a
given installation, and both are counted. The numbers below say how the tool
behaves on this code, not on PHP applications in general.

## Summary

Precision (79 findings):

| Verdict | Count |
|---------|-------|
| TP | 55 |
| True flow, low impact | 12 |
| FP | 12 |
| **Total** | **79** |
| Precision, TP only | 55 / 79 = 69.6% |
| Precision, TP and true flows | 67 / 79 = 84.8% |

Recall (in-scope intended weaknesses, module x level, low/medium/high only):

| Item | Count |
|------|-------|
| In-scope units | 25 |
| Detected | 18 |
| Missed | 7 |
| **Recall** | **18 / 25 = 72.0%** |
| Recall without stored and DOM XSS (out of scope by design, 6 units) | 18 / 19 = 94.7% |

Scope: a unit is in scope when the module's intended weakness is an injection
flaw that one of the seven rules names, and the attacker's data reaches the
sink by taint from a modelled source within one request. The 25 units are:
`exec`, `fi`, `sqli`, `sqli_blind`, `xss_r`, `xss_s`, `xss_d` and `csp` at
three levels each (24), and `api` at high (1). The 7 misses are `sqli` high,
`xss_s` low, medium and high, and `xss_d` low, medium and high (see
[Misses](#misses)).

Real flaws that are not the intended weakness of their module are not counted
in recall. Many TPs are of this kind: SQL injection in `brute`, `bac` and
`authbypass`; XSS in `brute`, `captcha`, `upload`, `api`, `cryptography`,
`sqli` and the helper pages; path traversal in the help and source viewers.

## Findings

Paths are relative to the DVWA root. "Location" is the sink, as reported.
`dvwaHtmlEcho`, `dvwaHelpHtmlEcho` and `dvwaSourceHtmlEcho` are the page
renderers in `dvwa/includes/dvwaPage.inc.php` (sinks at lines 389, 461 and
497). Every module page builds `$page['body']` and passes it to one of them,
so most XSS findings are located there; the source column names the page.

When a source sits inside a string literal that spans several lines, the
reported source line is the first line of the statement, not the line of the
source itself (for example `cryptography/source/low.php:52` for a
`$_SERVER['PHP_SELF']` on line 56).

### php/reflected-xss (42)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| dvwaPage.inc.php:389 | `$_COOKIE['theme']` (dvwaPage.inc.php:194) | True flow, low impact | Cookie printed raw into `<body class="...">`. Needs the victim to carry a planted cookie; no page sets it from request data. |
| dvwaPage.inc.php:461 | `$_COOKIE['theme']` | True flow, low impact | Same cookie, help page renderer. |
| dvwaPage.inc.php:497 | `$_COOKIE['theme']` | True flow, low impact | Same cookie, source page renderer. |
| dvwaPage.inc.php:389 | `$_COOKIE['security']` (dvwaPage.inc.php:205) | FP | dvwaPage.inc.php:22 resets the cookie to a fixed level unless it is in `array('low','medium','high','impossible')`. |
| dvwaPage.inc.php:389 | `$_COOKIE['user_role']` (bac/source/low.php:89) | True flow, low impact | Broken Access Control, low. Cookie printed raw; same cookie-planting condition as `theme`. |
| dvwaPage.inc.php:389 | `$_GET['username']` (brute/source/low.php:5) | TP | Brute Force, low. The name is printed after a successful login, and the SQL injection in the same query makes the login succeed with markup in the name (`admin' #<script>...`). |
| dvwaPage.inc.php:389 | `$_GET['username']` (brute/source/medium.php:5) | FP | Brute Force, medium. Printed only when the escaped value equals an existing user name. |
| dvwaPage.inc.php:389 | `$_GET['username']` (brute/source/high.php:8) | FP | Brute Force, high. Same condition. |
| dvwaPage.inc.php:389 | `$_POST['username']` (brute/source/impossible.php:8) | FP | Brute Force, impossible. Same condition, with a prepared statement. |
| dvwaPage.inc.php:389 | `$_POST['password_new']`, `$_POST['password_conf']` (captcha/source/low.php:8-9) | TP (2) | Insecure CAPTCHA, low. Printed raw into `value="..."` of hidden inputs. Needs a valid reCAPTCHA token in the POST, which the attacker can solve and embed; no anti-CSRF token. |
| dvwaPage.inc.php:389 | `$_POST['password_new']`, `$_POST['password_conf']` (captcha/source/medium.php:8-9) | TP (2) | Insecure CAPTCHA, medium. Same as low. |
| dvwaPage.inc.php:389 | `$_POST['include']` (csp/source/low.php:14) | TP | CSP Bypass, low. Intended weakness: the value becomes a `<script src>`. |
| dvwaPage.inc.php:389 | `$_POST['include']` (csp/source/medium.php:15) | TP | CSP Bypass, medium. Intended weakness: raw HTML, CSP allows a known nonce. |
| dvwaPage.inc.php:389 | `$_POST['include']` (csp/source/high.php:9) | TP | CSP Bypass, high. Raw HTML; a `<script src="source/jsonp.php?callback=...">` passes `script-src 'self'`. |
| dvwaPage.inc.php:389 | `$_POST['include']` (csp/source/impossible.php:10) | True flow, low impact | CSP Bypass, impossible. Still printed raw, and `jsonp.php` still accepts a callback. At this level the session cookie is `SameSite=Strict` (dvwaPage.inc.php:50-52), so a cross-site POST arrives logged out; only self-injection remains. A real defect hidden by browser settings. |
| dvwaPage.inc.php:389 | `$_REQUEST['id']` (sqli/source/low.php:5) | TP | SQL Injection, low. `{$id}` is printed in each result row; `' OR 1=1 #<script>...` returns rows. |
| dvwaPage.inc.php:389 | `$_POST['id']` (sqli/source/medium.php:5) | TP | SQL Injection, medium. `mysqli_real_escape_string` does not touch `<>`; `1 #<script>alert(1)</script>` returns a row and is printed. |
| dvwaPage.inc.php:389 | `$_GET['name']` (xss_r/source/low.php:8) | TP | Reflected XSS, low. No filter. |
| dvwaPage.inc.php:389 | `$_GET['name']` (xss_r/source/medium.php:8) | TP | Reflected XSS, medium. Removes only the literal `<script>`. |
| dvwaPage.inc.php:389 | `$_GET['name']` (xss_r/source/high.php:8) | TP | Reflected XSS, high. The regex only removes `<script`; `<img onerror>` passes. |
| dvwaPage.inc.php:389 | `$_FILES['uploaded']['name']` (upload/source/low.php:6) | TP | File Upload, low. `basename()` of the client file name is printed raw in `<pre>` after the move succeeds. A name such as `<img src=x onerror=alert(1)>.jpg` has no `/` and is a valid file name on Linux. No anti-CSRF token; a cross-site multipart POST can set the file name. Not the module's intended weakness. |
| dvwaPage.inc.php:389 | `$_FILES['uploaded']['name']` (upload/source/medium.php:6) | TP | File Upload, medium. Same; the type check uses the client-sent MIME type. |
| dvwaPage.inc.php:389 | `$_FILES['uploaded']['name']` (upload/source/high.php:6) | TP | File Upload, high. Same; the name must end in `.jpg`, `.jpeg` or `.png` and the content must be a real image, both chosen by the attacker. |
| dvwaPage.inc.php:389 | `$_FILES['uploaded']['name']` (upload/source/impossible.php:8) | FP | File Upload, impossible. Only the extension reaches the output, and line 26 accepts it only when `strtolower($uploaded_ext)` is `jpg`, `jpeg` or `png`. |
| dvwaPage.inc.php:389 | `$_SERVER['REQUEST_URI']` (api/source/low.php:9) | TP | API, low. The URI is placed inside a JavaScript string, `const url = '...'` (line 47). A `'` in the path is sent unencoded by browsers and ends the string: `index.php/';alert(1)//`. Depends on the server passing path info to `index.php`; not verified by running. Not the module's intended weakness. |
| dvwaPage.inc.php:389 | `$_SERVER['REQUEST_URI']` (api/source/medium.php:3) | TP | API, medium. Same construct (lines 31 and 51). Same condition. |
| dvwaPage.inc.php:389 | `$_SERVER['PHP_SELF']` (api/source/medium.php:78) | TP | API, medium. Printed raw in `<form action="...">` (line 83). `PHP_SELF` includes the decoded path info, so `index.php/"><script>...` breaks out of the attribute. Depends on the server passing path info; not verified by running. |
| dvwaPage.inc.php:389 | `$_SERVER['PHP_SELF']` (cryptography/source/low.php:52) | TP | Cryptography, low. Same `<form action>` construct (line 56). Same condition. |
| dvwaPage.inc.php:389 | `$_SERVER['PHP_SELF']` (cryptography/source/low.php:101) | TP | Cryptography, low. Second form (line 102). |
| dvwaPage.inc.php:389 | `$_SERVER['PHP_SELF']` (cryptography/source/medium.php:99) | TP | Cryptography, medium. Same construct (line 100). |
| dvwaPage.inc.php:497 | `$_POST['username']` (csrf/test_credentials.php:12) | TP | CSRF helper page. The name is printed in `Wrong password for '...'`; escaping for SQL does not touch `<>`; no anti-CSRF token. |
| dvwaPage.inc.php:497 | `$_POST['id']` (sqli/session-input.php:12) | TP | SQL Injection helper page. The value is stored in the session and printed raw in the same response. |
| dvwaPage.inc.php:497 | `$_GET['id']`, `$_GET['security']` (view_source.php:12-13) | TP (2) | Source viewer, any level. Both printed raw in `<h2>` (line 88). |
| vulnerabilities/csp/source/jsonp.php:12 | `$_GET['callback']` | TP | CSP Bypass, high. JSONP callback: served as `application/json`, so not HTML, but loaded as a script it runs attacker JavaScript under `script-src 'self'`. This is the intended gadget. |
| api/src/HealthController.php:184 | `php://input` (HealthController.php:46) | FP | API `health/echo`. The value is passed through `json_encode` and the response is `Content-Type: application/json` (api/public/index.php:12). Not rendered as HTML, and a JSON object is not valid as a script. |
| api/src/OrderController.php:334 | `php://input` (OrderController.php:185) | FP | API `order` create. Same: JSON-encoded, served as JSON. |
| api/src/OrderController.php:334 | `php://input` (OrderController.php:245) | FP | API `order` update. Same. |
| api/src/UserController.php:295 | `php://input` (UserController.php:161) | FP | API `user` create. Same. |
| api/src/UserController.php:295 | `php://input` (UserController.php:215) | FP | API `user` update. Same. |

### php/sql-injection (14)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| authbypass/change_user_details.php:48 | `php://input` (line 26) | TP | Authorisation Bypass, low to high. `first_name`, `surname` and `id` from the JSON body are concatenated into an `UPDATE`. Not the module's intended weakness. |
| bac/source/low.php:81 | `$_SERVER['HTTP_X_FORWARDED_FOR']` (line 77) | TP | Broken Access Control, low. The header is placed in a quoted string of an `INSERT` into `bac_log`. Not the module's intended weakness. |
| bac/source/medium.php:73 | `$_SERVER['HTTP_X_FORWARDED_FOR']` (line 69) | TP | Broken Access Control, medium. Same. |
| brute/source/low.php:13 | `$_GET['username']` | TP | Brute Force, low. Quoted string built from raw input. Not the module's intended weakness, but real. |
| sqli/source/low.php:11 | `$_REQUEST['id']` | TP | SQL Injection, low (MySQL branch). |
| sqli/source/low.php:34 | `$_REQUEST['id']` | TP | SQL Injection, low (SQLite branch). |
| sqli/source/medium.php:12 | `$_POST['id']` (line 5) | TP | SQL Injection, medium (MySQL branch). `mysqli_real_escape_string` at line 7, then `WHERE user_id = $id` without quotes at line 11: `1 OR 1=1` has nothing to escape and returns every row. |
| sqli/source/medium.php:30 | `$_POST['id']` (line 5) | TP | SQL Injection, medium (SQLite branch). Same query text, same escape, on the SQLite connection. |
| sqli_blind/source/low.php:13 | `$_GET['id']` | TP | Blind SQL Injection, low (MySQL branch). |
| sqli_blind/source/low.php:34 | `$_GET['id']` | TP | Blind SQL Injection, low (SQLite branch). |
| sqli_blind/source/medium.php:15 | `$_POST['id']` (line 5) | TP | Blind SQL Injection, medium (MySQL branch, the default). Escaped at line 10, used without quotes at line 13. |
| sqli_blind/source/medium.php:36 | `$_POST['id']` | TP | Blind SQL Injection, medium (SQLite branch). The escape at line 10 is inside the MySQL `case` only, so nothing is escaped here. |
| sqli_blind/source/high.php:13 | `$_COOKIE['id']` | TP | Blind SQL Injection, high (MySQL branch). The attacker sets the cookie through `cookie-input.php`. |
| sqli_blind/source/high.php:35 | `$_COOKIE['id']` | TP | Blind SQL Injection, high (SQLite branch). |

`bac` medium reads `$_GET['user_id']` into three queries (lines 21, 28 and
71) only after `preg_match('/^\d+$/', ...)` passed; none of them is reported.

### php/command-injection (7)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| exec/source/low.php:10, :14 | `$_REQUEST['ip']` | TP (2) | Command Injection, low. No filter. |
| exec/source/medium.php:19, :23 | `$_REQUEST['ip']` | TP (2) | Command Injection, medium. Only `&&` and `;` are removed; `|` and `&` pass. |
| exec/source/high.php:26, :30 | `$_REQUEST['ip']` | TP (2) | Command Injection, high. `'| '` (with a space) is removed, `|` followed by a command is not. |
| api/src/HealthController.php:88 | `php://input` (line 84) | TP | API, high. Intended weakness: `target` from the JSON body is appended to `ping -c 4 `. |

`exec` impossible is not reported: each octet passes `is_numeric()` before the
address is rebuilt.

### php/file-inclusion (3)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| fi/index.php:36 | `$_GET['page']` (fi/source/low.php:4) | TP | File Inclusion, low. No filter. |
| fi/index.php:36 | `$_GET['page']` (fi/source/medium.php:4) | TP | File Inclusion, medium. Non-recursive `str_replace`; `....//` and absolute paths pass. |
| fi/index.php:36 | `$_GET['page']` (fi/source/high.php:4) | TP | File Inclusion, high. `fnmatch("file*", ...)` accepts `file:///etc/passwd`. |

`fi` impossible is not reported: the value is checked with `in_array` against
four fixed names.

### php/path-traversal (13)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| view_help.php:20 | `$_GET['id']` | True flow, low impact | `file_get_contents(".../{$id}/help/help.php")`, then `eval`. Fixed suffix `/help/help.php`. |
| view_help.php:22 | `$_GET['id']`, `$_GET['locale']` | TP (2) | `file_get_contents(".../{$id}/help/help.{$locale}.php")`, and the contents are passed to `eval`: any local file ending in `.php` can be chosen and is executed (local file inclusion). Reaching files outside `help/` assumes PHP resolves `..` after the non-existent `help.<locale>` segment textually, which plain-file paths do; not verified by running. |
| view_source.php:66 | `$_GET['id']`, `$_GET['security']` | TP (2) | `security=../../../config/config.inc` with `id=fi` prints `config/config.inc.php`, which holds the database password. Any `.php` file can be read as source. |
| view_source.php:71 | `$_GET['id']`, `$_GET['security']` | True flow, low impact (2) | Same, but only files ending in `.js` can be read. |
| view_source_all.php:14, :18, :22, :26 | `$_GET['id']` | True flow, low impact (4) | Only files named `source/low.php`, `source/medium.php`, `source/high.php` or `source/impossible.php` can be reached. |
| upload/source/impossible.php:43 | `$_FILES['uploaded']['name']` (line 8) | FP | File Upload, impossible. The path holds a random name plus the extension, which line 26 restricts to `jpg`, `jpeg` or `png`. The extension is cut after the last `.`, and PHP removes directory parts from the client file name, so it cannot hold a `/` either. |
| upload/source/impossible.php:54 | `$_FILES['uploaded']['name']` (line 8) | FP | Same path, passed to `unlink()`. |

### php/code-injection (0)

No findings. The two `eval` calls in `view_help.php` run the contents of a
file chosen by the request, not request data; the path is reported by
`php/path-traversal` at the same lines.

### php/unsafe-deserialization (0)

No findings. DVWA has no `unserialize()` call on request data.

## Coverage of DVWA modules

"Present" means the level's code contains the intended weakness, read by
hand. Weak filters that can still be bypassed count as present.

| Module | Level | Present | Reported | Note |
|--------|-------|---------|----------|------|
| exec | low | yes | yes | |
| exec | medium | yes | yes | Blacklist of `&&` and `;`. |
| exec | high | yes | yes | Blacklist misses `|` without a space. |
| fi | low | yes | yes | |
| fi | medium | yes | yes | Non-recursive `str_replace`. |
| fi | high | yes | yes | `fnmatch("file*")` allows `file://`. |
| sqli | low | yes | yes | |
| sqli | medium | yes | yes | Both branches. `mysqli_real_escape_string` on a value used without quotes; the trace says it is placed outside quotes. |
| sqli | high | yes | **no** | Value read from `$_SESSION`, written by another request. |
| sqli_blind | low | yes | yes | |
| sqli_blind | medium | yes | yes | Both branches. The MySQL branch (the default) escapes a value used without quotes; the SQLite branch does not escape. |
| sqli_blind | high | yes | yes | Cookie source. |
| xss_r | low | yes | yes | |
| xss_r | medium | yes | yes | |
| xss_r | high | yes | yes | |
| xss_s | low | yes | **no** | Stored XSS: second order. |
| xss_s | medium | yes | **no** | Stored XSS: `name` field, `str_replace('<script>')`. |
| xss_s | high | yes | **no** | Stored XSS: `name` field, regex filter. |
| xss_d | low | yes | **no** | DOM XSS in JavaScript. |
| xss_d | medium | yes | **no** | DOM XSS; the PHP check on `<script` does not stop `</option><img onerror>`. |
| xss_d | high | yes | **no** | DOM XSS; the server allow-list is bypassed with a `#` fragment. |
| csp | low | yes | yes | |
| csp | medium | yes | yes | |
| csp | high | yes | yes | Both the raw `include` and the `jsonp.php` callback are reported. |
| api | high | yes | yes | Command injection in `HealthController::checkConnectivity`; source is the JSON request body. |
| api | low, medium | n/a | n/a | Out of scope: old API version and mass assignment (authorization). A side XSS through `REQUEST_URI` and `PHP_SELF` is reported as TP. |
| brute | all | n/a | n/a | Out of scope: missing rate limiting. A side SQL injection in low is reported as TP. |
| csrf | all | n/a | n/a | Out of scope: missing anti-CSRF token. |
| captcha | all | n/a | n/a | Out of scope: CAPTCHA logic. A side XSS in low and medium is reported as TP. |
| upload | all | n/a | n/a | Out of scope: unrestricted file type. No rule models writing an uploaded file into the web root. A side XSS through the file name in low, medium and high is reported as TP. |
| weak_id | all | n/a | n/a | Out of scope: predictable session ids. |
| javascript | all | n/a | n/a | Out of scope: client-side token logic. |
| authbypass | all | n/a | n/a | Out of scope: missing authorization. A side SQL injection through the JSON body is reported as TP. |
| bac | all | n/a | n/a | Out of scope: broken access control. A side SQL injection through `X-Forwarded-For` in low and medium is reported as TP. |
| open_redirect | all | n/a | n/a | Out of scope: none of the seven rules models a `Location` header. |
| cryptography | all | n/a | n/a | Out of scope: weak cryptography. A side XSS through `PHP_SELF` in low and medium is reported as TP. |
| ai | all | n/a | n/a | Out of scope: prompt injection. Output is HTML-encoded. |

The `$_SERVER`, `$_FILES` and `php://input` sources add no in-scope unit.
Apart from `api` high, which was already counted, the flaws they reach are not
the intended weakness of their module.

## False positives

12 findings, from four causes.

### A check that comes after the value was copied (3 findings)

The tool learns from a check about the variable, element or property that is
checked, and from that point on. In `upload` impossible the extension is
copied into `$random_name` first and checked afterwards. The check clears
`$uploaded_ext`, but the copy made earlier keeps its taint. This gives one XSS
and two path-traversal findings.

```php
// vulnerabilities/upload/source/impossible.php:9, 19, 26
$uploaded_ext  = substr( $uploaded_name, strrpos( $uploaded_name, '.' ) + 1);
...
$random_name   =  bin2hex( random_bytes(16) ) . '.' . $uploaded_ext;
...
if( ( strtolower( $uploaded_ext ) == 'jpg' || strtolower( $uploaded_ext ) == 'jpeg' || strtolower( $uploaded_ext ) == 'png' ) &&
```

Feature that would address it: remember which values were derived from which,
so that a check on one also clears what was built from it. That is a
relational analysis; the taint analysis here tracks each value on its own.

### A check in one function, a read in another (1 finding)

The `security` cookie is checked against an allow-list at the top of
`dvwaPage.inc.php`, and the failing branch replaces it with a constant inside
`dvwaSecurityLevelSet()`. The value is read again from `$_COOKIE` inside
`dvwaSecurityLevelGet()`. What a check proves is kept inside the function
where the check is, so the read in the other function is tainted.

```php
// dvwa/includes/dvwaPage.inc.php:21-22
$security_levels = array('low', 'medium', 'high', 'impossible');
if( !isset( $_COOKIE[ 'security' ] ) || !in_array( $_COOKIE[ 'security' ], $security_levels ) ) {
```

```php
// dvwa/includes/dvwaPage.inc.php:204-206
if (isset($_COOKIE['security'])) {
	return $_COOKIE[ 'security' ];
}
```

Feature that would address it: carry the guards on superglobal elements
established in top-level code into the functions called after the check.

### Output only after a match against stored data (3 findings)

In `brute` medium, high and impossible, the user name is printed only when the
login succeeds, which requires the escaped name to equal a user name stored in
the database. No stored name contains markup. The tool has no way to know
that the condition limits the value.

```php
// vulnerabilities/brute/source/medium.php:14-23
$query  = "SELECT * FROM `users` WHERE user = '$user' AND password = '$pass';";
...
if( $result && mysqli_num_rows( $result ) == 1 ) {
	...
	$html .= "<p>Welcome to the password protected area {$user}</p>";
```

This is hard to address in a taint analysis. A user would mark it as
reviewed. In real code the same echo is a weakness the day a user name with
markup is allowed.

### Output that is not HTML (5 findings)

The API controllers echo a JSON-encoded body that holds request data, and the
front controller sets `Content-Type: application/json` for every response.
The rule treats every `echo` as HTML output.

```php
// vulnerabilities/api/public/index.php:12
header("Content-Type: application/json; charset=UTF-8");
```

```php
// vulnerabilities/api/src/HealthController.php:48-51
$words = $input['words'];
...
$response['body'] = json_encode (array ("reply" => $words));
```

Feature that would address it: track the `Content-Type` set with `header()`
in the request, and drop the `html` kind at `echo` when the response is
declared as JSON or plain text. Modelling `json_encode` as removing the `html`
kind would be wrong: without `JSON_HEX_TAG` it leaves `<` and `>` intact, and
its output is often placed in an HTML page.

## Misses

### Escaped values placed by a format string (not in DVWA, not counted)

A value escaped for a quoted literal and placed outside quotes is reported
when the string is built with `.`, `.=` or interpolation. It is not reported
when `sprintf`, `vsprintf`, `str_replace` or `strtr` places it: those calls
are not read as building a string, so the value keeps its escaped state and
`$q = sprintf('... WHERE id = %d', $id)` is clean. DVWA does not do this. The
other limits of the quoting context are in
[Quoting context](design.md#quoting-context).

### Session as a source, written by another request (sqli high)

The value comes from `$_SESSION['id']`, which `sqli/session-input.php` sets
from `$_POST['id']` in a separate request. `$_SESSION` is not a source, and
the analysis has no notion of state shared between requests.

```php
// vulnerabilities/sqli/source/high.php:3-10
if( isset( $_SESSION [ 'id' ] ) ) {
	$id = $_SESSION[ 'id' ];
	...
	$query  = "SELECT first_name, last_name FROM users WHERE user_id = '$id' LIMIT 1;";
```

Feature that would address it: a store model that links writes to a
`$_SESSION` key in one entry point with reads of the same key in another. A
cheaper option is to treat `$_SESSION` reads as a low-precision source.

### Stored XSS (xss_s low, medium, high)

The input is written to the `guestbook` table and printed by `dvwaGuestbook()`
on a later request. This is a second-order flow through the database, out of
scope by design.

```php
// vulnerabilities/xss_s/source/low.php:16
$query  = "INSERT INTO guestbook ( comment, name ) VALUES ( '$message', '$name' );";
```

```php
// dvwa/includes/dvwaPage.inc.php:611
$query  = "SELECT name, comment FROM guestbook";
```

Feature that would address it: the same store model as for the session,
keyed by table and column.

### DOM XSS (xss_d low, medium, high)

The sink is `document.write` in JavaScript emitted by the page. No PHP value
reaches it; the data comes from `document.location` in the browser.

```php
// vulnerabilities/xss_d/index.php:52-53
var lang = document.location.href.substring(document.location.href.indexOf("default=")+8);
document.write("<option value='" + lang + "'>" + $decodeURI(lang) + "</option>");
```

Feature that would address it: a JavaScript analysis. Out of scope for a PHP
analyzer.

### Code chosen through a file path (not counted)

`view_help.php` passes the contents of a file chosen by the request to `eval`.
`file_get_contents` is modelled as returning file data whose taint does not
come from the path, so `php/code-injection` does not report the two `eval`
calls. The flaw is still reported, by `php/path-traversal` on the
`file_get_contents` call of the same lines. Reporting it under
`php/code-injection` as well would need a model of "code read from a path the
request chose", which is a file inclusion in all but name.

## Changes since the first run

The first run of this evaluation used an earlier state of the tool, before
validation guards and before the sources beyond the four request arrays, with
the same DVWA commit. The column "v0.2.0" is the tag of that name. The column
"Quoting context" is the commit after it that adds quoting context.

| Item | First run | v0.2.0 | Quoting context |
|------|-----------|-----------|-----------|
| Findings | 66 | 76 | 79 |
| TP | 41 | 52 | 55 |
| True flow, low impact | 13 | 12 | 12 |
| FP | 12 | 12 | 12 |
| Precision, TP only | 62.1% | 68.4% | 69.6% |
| Precision, TP and true flows | 81.8% | 84.2% | 84.8% |
| Detected units | 16 / 25 | 17 / 25 | 18 / 25 |
| Recall | 64.0% | 68.0% | 72.0% |
| Recall without stored and DOM XSS | 84.2% | 89.5% | 94.7% |

* Validation guards (`is_numeric`, `in_array` with a constant list, anchored
  `preg_match`): 7 FPs removed (`bac` medium 4, `exec` impossible 2, `fi`
  impossible 1).
* `file_get_contents` no longer passes the taint of its path to its result,
  and `highlight_string` removes the `html` kind: 1 FP removed
  (`view_source_all.php`), and the 3 `php/code-injection` findings in
  `view_help.php` removed (2 TP, 1 true flow, low impact).
* `$_SERVER` sources: 8 TPs added (6 XSS through `REQUEST_URI` and
  `PHP_SELF`, 2 SQL injection through `X-Forwarded-For`).
* `$_FILES` source: 3 TPs added (`upload` low, medium, high) and 3 FPs added
  (`upload` impossible).
* `php://input` source: 2 TPs added (`api` high command injection, which
  turns that unit into detected, and `authbypass` SQL injection) and 5 FPs
  added (JSON API responses).
* Quoting context: 3 TPs added, all SQL
  injection. `sqli` medium (MySQL and SQLite branches, lines 12 and 30) and
  `sqli_blind` medium (MySQL branch, line 15) escape the id with
  `mysqli_real_escape_string` and use it without quotes. `sqli` medium and
  `sqli_blind` medium turn into detected. The other 76 findings and their
  verdicts are the same.

## Reproducing

```sh
# Build the tool.
git clone https://github.com/santyxswc/sink-php.git
git -C sink-php checkout main
cd sink-php
go build -o sink-php-eval ./cmd/sink-php
cd ..

# Get DVWA at the evaluated commit.
git clone https://github.com/digininja/DVWA.git
git -C DVWA checkout 5c41a21910ff71d9aabfa356193c2fb9af035661

# Scan. Exit status 1 means findings were reported.
cd DVWA
../sink-php/sink-php-eval scan . --stats -o dvwa-eval.txt
../sink-php/sink-php-eval scan . --format sarif -o dvwa-eval.sarif

# Inspect the IR of one file when checking a miss.
../sink-php/sink-php-eval dump ir vulnerabilities/sqli/source/medium.php
```

The report should list 79 findings in 176 files. Building the tag `v0.2.0`
instead gives the 76 findings without the three of quoting context. Every
finding was reviewed by hand.
