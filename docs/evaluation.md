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
| Tool | `sink-php`, commit `d558137` |
| Target | DVWA, upstream `master`, commit `5c41a21910ff71d9aabfa356193c2fb9af035661` (2026-12-11) |
| Date | 2026-12-17 |
| Command | `sink-php scan . --stats -o dvwa-eval.txt`, run from the DVWA root |
| Rules | the built-in pack: `php/sql-injection`, `php/reflected-xss`, `php/command-injection`, `php/file-inclusion`, `php/path-traversal`, `php/code-injection`, `php/unsafe-deserialization` |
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

Precision (66 findings):

| Verdict | Count |
|---------|-------|
| TP | 41 |
| True flow, low impact | 13 |
| FP | 12 |
| **Total** | **66** |
| Precision, TP only | 41 / 66 = 62.1% |
| Precision, TP and true flows | 54 / 66 = 81.8% |

Recall (in-scope intended weaknesses, module x level, low/medium/high only):

| Item | Count |
|------|-------|
| In-scope units | 25 |
| Detected | 16 |
| Missed | 9 |
| **Recall** | **16 / 25 = 64.0%** |
| Recall without stored and DOM XSS (out of scope by design, 6 units) | 16 / 19 = 84.2% |

The 25 units are: `exec`, `fi`, `sqli`, `sqli_blind`, `xss_r`, `xss_s`,
`xss_d` and `csp` at three levels each (24), and `api` at high (1). The 9
misses are `sqli` medium and high, `xss_s` low, medium and high, `xss_d` low,
medium and high, and `api` high. `sqli_blind` medium counts as detected, but
only its SQLite branch was reported (see [Misses](#misses)).

## Findings

Paths are relative to the DVWA root. "Location" is the sink, as reported.
`dvwaHtmlEcho`, `dvwaHelpHtmlEcho` and `dvwaSourceHtmlEcho` are the page
renderers in `dvwa/includes/dvwaPage.inc.php` (sinks at lines 389, 461 and
497). Every module page builds `$page['body']` and passes it to one of them,
so most XSS findings are located there; the source column names the page.

### php/reflected-xss (29)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| dvwaPage.inc.php:389 | `$_COOKIE['theme']` (dvwaPage.inc.php:194) | True flow, low impact | Cookie printed raw into `<body class="...">`. Needs the victim to carry a planted cookie; no page sets it from request data. |
| dvwaPage.inc.php:461 | `$_COOKIE['theme']` | True flow, low impact | Same cookie, help page renderer. |
| dvwaPage.inc.php:497 | `$_COOKIE['theme']` | True flow, low impact | Same cookie, source page renderer. |
| dvwaPage.inc.php:389 | `$_COOKIE['security']` (dvwaPage.inc.php:205) | FP | dvwaPage.inc.php:22 resets the cookie to a fixed level unless it is in `array('low','medium','high','impossible')`. |
| dvwaPage.inc.php:389 | `$_COOKIE['user_role']` (bac/source/low.php:89) | True flow, low impact | Broken Access Control, low. Cookie printed raw; same cookie-planting condition as `theme`. |
| dvwaPage.inc.php:389 | `$_GET['user_id']` (bac/source/medium.php:17) | FP | Broken Access Control, medium. `preg_match('/^\d+$/')` guard; the printed fields are database rows, not the request value. |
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
| dvwaPage.inc.php:497 | `$_POST['username']` (csrf/test_credentials.php:12) | TP | CSRF helper page. The name is printed in `Wrong password for '...'`; escaping for SQL does not touch `<>`; no anti-CSRF token. |
| dvwaPage.inc.php:497 | `$_POST['id']` (sqli/session-input.php:12) | TP | SQL Injection helper page. The value is stored in the session and printed raw in the same response. |
| dvwaPage.inc.php:497 | `$_GET['id']`, `$_GET['security']` (view_source.php:12-13) | TP (2) | Source viewer, any level. Both printed raw in `<h2>` (line 88). |
| dvwaPage.inc.php:497 | `$_GET['id']` (view_source_all.php:12) | FP | The request value only selects a file. What is printed is the file's contents passed through `highlight_string()`, which HTML-encodes. |
| vulnerabilities/csp/source/jsonp.php:12 | `$_GET['callback']` | TP | CSP Bypass, high. JSONP callback: served as `application/json`, so not HTML, but loaded as a script it runs attacker JavaScript under `script-src 'self'`. This is the intended gadget. |

### php/sql-injection (11)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| bac/source/medium.php:22 | `$_GET['user_id']` | FP | Broken Access Control, medium. `preg_match('/^\d+$/', ...)` at line 14 guards every use. |
| bac/source/medium.php:29 | `$_GET['user_id']` | FP | Same guard. |
| bac/source/medium.php:73 | `$_GET['user_id']` | FP | Same guard. |
| brute/source/low.php:13 | `$_GET['username']` | TP | Brute Force, low. Quoted string built from raw input. Not the module's intended weakness, but real. |
| sqli/source/low.php:11 | `$_REQUEST['id']` | TP | SQL Injection, low (MySQL branch). |
| sqli/source/low.php:34 | `$_REQUEST['id']` | TP | SQL Injection, low (SQLite branch). |
| sqli_blind/source/low.php:13 | `$_GET['id']` | TP | Blind SQL Injection, low (MySQL branch). |
| sqli_blind/source/low.php:34 | `$_GET['id']` | TP | Blind SQL Injection, low (SQLite branch). |
| sqli_blind/source/medium.php:36 | `$_POST['id']` | TP | Blind SQL Injection, medium (SQLite branch). The escape at line 10 is inside the MySQL `case` only. |
| sqli_blind/source/high.php:13 | `$_COOKIE['id']` | TP | Blind SQL Injection, high (MySQL branch). The attacker sets the cookie through `cookie-input.php`. |
| sqli_blind/source/high.php:35 | `$_COOKIE['id']` | TP | Blind SQL Injection, high (SQLite branch). |

### php/command-injection (8)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| exec/source/low.php:10, :14 | `$_REQUEST['ip']` | TP (2) | Command Injection, low. No filter. |
| exec/source/medium.php:19, :23 | `$_REQUEST['ip']` | TP (2) | Command Injection, medium. Only `&&` and `;` are removed; `|` and `&` pass. |
| exec/source/high.php:26, :30 | `$_REQUEST['ip']` | TP (2) | Command Injection, high. `'| '` (with a space) is removed, `|` followed by a command is not. |
| exec/source/impossible.php:22, :26 | `$_REQUEST['ip']` | FP (2) | Command Injection, impossible. Each of the four octets must pass `is_numeric()` and the address is rebuilt from them; no shell metacharacter survives. |

### php/file-inclusion (4)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| fi/index.php:36 | `$_GET['page']` (fi/source/low.php:4) | TP | File Inclusion, low. No filter. |
| fi/index.php:36 | `$_GET['page']` (fi/source/medium.php:4) | TP | File Inclusion, medium. Non-recursive `str_replace`; `....//` and absolute paths pass. |
| fi/index.php:36 | `$_GET['page']` (fi/source/high.php:4) | TP | File Inclusion, high. `fnmatch("file*", ...)` accepts `file:///etc/passwd`. |
| fi/index.php:36 | `$_GET['page']` (fi/source/impossible.php:4) | FP | File Inclusion, impossible. `in_array` against four fixed names, then `exit`. |

### php/code-injection (3)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| view_help.php:20 | `$_GET['id']` | True flow, low impact | `eval('?>' . file_get_contents(".../{$id}/help/help.php"))`. The request picks a file, it does not supply code, and the name must end in `/help/help.php`. |
| view_help.php:22 | `$_GET['id']`, `$_GET['locale']` | TP (2) | Same construct with `help.{$locale}.php`: any local file ending in `.php` can be chosen and is executed (local file inclusion). The rule name overstates it: the code is chosen, not written. Reaching files outside `help/` assumes PHP resolves `..` after the non-existent `help.<locale>` segment textually, which plain-file paths do; not verified by running. |

### php/path-traversal (11)

| Location | Source | Verdict | Reason |
|----------|--------|---------|--------|
| view_help.php:20 | `$_GET['id']` | True flow, low impact | Fixed suffix `/help/help.php`. |
| view_help.php:22 | `$_GET['id']`, `$_GET['locale']` | TP (2) | Any `.php` file, which is then executed; see the code-injection row. |
| view_source.php:66 | `$_GET['id']`, `$_GET['security']` | TP (2) | `security=../../../config/config.inc` with `id=fi` prints `config/config.inc.php`, which holds the database password. Any `.php` file can be read as source. |
| view_source.php:71 | `$_GET['id']`, `$_GET['security']` | True flow, low impact (2) | Same, but only files ending in `.js` can be read. |
| view_source_all.php:14, :18, :22, :26 | `$_GET['id']` | True flow, low impact (4) | Only files named `source/low.php`, `source/medium.php`, `source/high.php` or `source/impossible.php` can be reached. |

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
| sqli | medium | yes | **no** | `mysqli_real_escape_string` on a value used without quotes. |
| sqli | high | yes | **no** | Value read from `$_SESSION`, written by another request. |
| sqli_blind | low | yes | yes | |
| sqli_blind | medium | yes | partly | SQLite branch reported; the MySQL branch (the default) escapes without quotes and was missed. Counted as detected. |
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
| api | high | yes | **no** | Command injection in `HealthController::checkConnectivity`, source is the JSON request body. |
| api | low, medium | n/a | n/a | Out of scope: old API version and mass assignment (authorization). |
| brute | all | n/a | n/a | Out of scope: missing rate limiting. A side SQL injection in low is reported as TP. |
| csrf | all | n/a | n/a | Out of scope: missing anti-CSRF token. |
| captcha | all | n/a | n/a | Out of scope: CAPTCHA logic. A side XSS in low and medium is reported as TP. |
| upload | all | n/a | n/a | Out of scope: unrestricted file type. No rule models `move_uploaded_file`, and `$_FILES` is not a source. |
| weak_id | all | n/a | n/a | Out of scope: predictable session ids. |
| javascript | all | n/a | n/a | Out of scope: client-side token logic. |
| authbypass | all | n/a | n/a | Out of scope: missing authorization. |
| bac | all | n/a | n/a | Out of scope: broken access control. |
| open_redirect | all | n/a | n/a | Out of scope: none of the seven rules models a `Location` header. |
| cryptography | all | n/a | n/a | Out of scope. |
| ai | all | n/a | n/a | Out of scope: prompt injection. Output is HTML-encoded. |

Real flaws seen while reading that are not intended weaknesses and were not
reported (not counted in recall):

* `bac/source/low.php:80` and `bac/source/medium.php:72`: SQL injection
  through `X-Forwarded-For` (`$_SERVER`).
* `authbypass/change_user_details.php:89`: SQL injection through the JSON
  request body (`php://input`).
* `upload/source/low.php:15` and `medium.php:43`: the uploaded file name
  (`$_FILES`) is printed raw.

## False positives

### Validation guards and allow-lists (8 findings)

The tool follows data, not conditions. A check that rejects or replaces the
value on one branch does not change the taint on the other branch. This
covers the `security` cookie, `bac` medium (4 findings), `exec` impossible (2)
and `fi` impossible.

```php
// dvwa/includes/dvwaPage.inc.php:21-22
$security_levels = array('low', 'medium', 'high', 'impossible');
if( !isset( $_COOKIE[ 'security' ] ) || !in_array( $_COOKIE[ 'security' ], $security_levels ) ) {
```

```php
// vulnerabilities/exec/source/impossible.php:15-17
if( ( is_numeric( $octet[0] ) ) && ( is_numeric( $octet[1] ) ) && ( is_numeric( $octet[2] ) ) && ( is_numeric( $octet[3] ) ) && ( sizeof( $octet ) == 4 ) ) {
	// If all 4 octets are int's put the IP back together.
	$target = $octet[0] . '.' . $octet[1] . '.' . $octet[2] . '.' . $octet[3];
```

Feature that would address it: refine taint on branch conditions, so that the
true branch of `in_array($x, <constant array>)`, `is_numeric($x)` or
`preg_match('/^\d+$/', $x)` marks `$x` as clean for the relevant kinds. The
`security` case also needs the write `$_COOKIE['security'] = ...` in
`dvwaSecurityLevelSet` to replace the cookie's taint.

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

### Taint through file contents and an encoder that is not modelled (1 finding)

`file_get_contents()` and `highlight_string()` are unknown code, so their
result carries the taint of their arguments. In `view_source_all.php` the
request only selects the file. The printed value is the file's contents, and
`highlight_string(..., true)` HTML-encodes them.

```php
// vulnerabilities/view_source_all.php:26-28
$impsrc = @file_get_contents("./{$id}/source/impossible.php");
$impsrc = str_replace(array('$html .='), array('echo'), $impsrc);
$impsrc = highlight_string($impsrc, true);
```

Feature that would address it: model `highlight_string` (and
`highlight_file`) as a sanitizer for the `html` kind, and model
`file_get_contents` as a source of file data whose taint does not come from
the path. The same default (result = join of the arguments) also produces the
database-row step in the `bac` medium XSS trace through `mysqli_query()` and
`mysqli_fetch_assoc()`.

## Misses

### Escaping trusted regardless of quoting (sqli medium, sqli_blind medium MySQL branch)

`mysqli_real_escape_string` is modelled as removing the `sql` kind in every
context. It only protects a value placed inside quotes. Here the value is a
number position without quotes, so `1 OR 1=1` passes untouched.

```php
// vulnerabilities/sqli/source/medium.php:7-11
$id = mysqli_real_escape_string($GLOBALS["___mysqli_ston"], $id);
...
$query  = "SELECT first_name, last_name FROM users WHERE user_id = $id;";
```

The rule pack documents this as a deliberate choice (`rules/php/sql.yaml`,
lines 132-133). Feature that would address it: track the quoting context of the
string being built, and keep the `sql` kind when an escaped value is
concatenated outside a quoted literal.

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

### JSON request body as a source (api high)

The command is built from `php://input`, decoded with `json_decode`. Only
`$_GET`, `$_POST`, `$_REQUEST` and `$_COOKIE` are sources, so the value is
untainted.

```php
// vulnerabilities/api/src/HealthController.php:84-88
$input = (array) json_decode(file_get_contents('php://input'), TRUE);
if (array_key_exists ("target", $input)) {
	$target = $input['target'];

	exec ("ping -c 4 " . $target, $output, $ret_var);
```

Feature that would address it: a source for `file_get_contents` and
`fopen`/`stream_get_contents` when the path is the constant `php://input`.
The same source would find the SQL injection in
`authbypass/change_user_details.php`. Sources for `$_SERVER` header keys and
`$_FILES[...]['name']` would find the other unreported flaws listed above.

## Reproducing

```sh
# Build the tool.
cd Analizador-SAST
go build -o sink-php-eval ./cmd/sink-php

# Get DVWA at the evaluated commit.
git clone https://github.com/digininja/DVWA.git
git -C DVWA checkout 5c41a21910ff71d9aabfa356193c2fb9af035661

# Scan. Exit status 1 means findings were reported.
cd DVWA
../Analizador-SAST/sink-php-eval scan . --stats -o dvwa-eval.txt
../Analizador-SAST/sink-php-eval scan . --format sarif -o dvwa-eval.sarif

# Inspect the IR of one file when checking a miss.
../Analizador-SAST/sink-php-eval dump ir vulnerabilities/sqli/source/medium.php
```

The report should list 66 findings in 176 files.
