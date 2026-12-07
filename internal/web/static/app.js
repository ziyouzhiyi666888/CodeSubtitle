(function () {
  'use strict';

  var $ = function (id) { return document.getElementById(id); };
  var enc = encodeURIComponent;

  var state = {
    pid: null,
    path: null,
    lang: 'text',
    lines: [],
    rowIndex: {},
    openSeq: 0,
    failCount: 0,
    partialLines: 0,
    cc: true,
    riskOnly: false,
    total: 0,
    done: 0,
    es: null,
    gen: 0,
    arch: null,
    labels: null,
    archView: false,
    archMode: 'layered',
    archCollapsed: {},
    pendingEntries: null,
    configured: false,
    keyMasked: '',
    providers: [],
    settings: {}
  };

  /* ---------------- 基础工具 ---------------- */

  function esc(s) {
    return String(s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  async function api(url, opts) {
    var res = await fetch(url, opts || {});
    var data = {};
    try { data = await res.json(); } catch (e) { data = {}; }
    if (!res.ok) throw new Error(data.error || ('请求失败 ' + res.status));
    return data;
  }

  var toastTimer = null;
  function toast(msg) {
    var el = $('toast');
    el.textContent = msg;
    el.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { el.hidden = true; }, 3200);
  }

  function showNotice(title, body) {
    $('noticeTitle').textContent = title;
    $('noticeBody').textContent = body;
    openModal('modalNotice');
  }

  /* ---------------- 语法高亮 ---------------- */

  var KEYWORDS = {
    go: 'package|import|func|return|var|const|type|struct|interface|map|chan|go|defer|select|case|switch|default|if|else|for|range|break|continue|fallthrough|goto|nil|true|false|iota|string|int|int8|int16|int32|int64|uint|uint8|uint16|uint32|uint64|byte|rune|float32|float64|bool|error|make|new|append|cap|len|panic|recover',
    python: 'def|class|return|if|elif|else|for|while|in|not|and|or|import|from|as|with|try|except|finally|raise|pass|break|continue|lambda|yield|global|nonlocal|assert|del|None|True|False|self|async|await',
    javascript: 'function|return|if|else|for|while|do|switch|case|default|break|continue|var|let|const|new|this|typeof|instanceof|in|of|try|catch|finally|throw|class|extends|super|import|export|from|as|async|await|yield|delete|void|null|undefined|true|false',
    typescript: 'function|return|if|else|for|while|do|switch|case|default|break|continue|var|let|const|new|this|typeof|instanceof|in|of|try|catch|finally|throw|class|extends|implements|interface|type|enum|namespace|public|private|protected|readonly|import|export|from|as|async|await|yield|null|undefined|true|false|string|number|boolean|any|void',
    java: 'public|private|protected|class|interface|extends|implements|static|final|void|new|return|if|else|for|while|do|switch|case|default|break|continue|try|catch|finally|throw|throws|import|package|this|super|null|true|false|int|long|double|float|boolean|char|byte|short|String|abstract|synchronized',
    c: 'int|char|float|double|void|long|short|unsigned|signed|struct|union|enum|typedef|static|const|extern|return|if|else|for|while|do|switch|case|default|break|continue|goto|sizeof|include|define|ifdef|ifndef|endif',
    cpp: 'int|char|float|double|void|long|short|unsigned|signed|struct|class|union|enum|typedef|template|typename|namespace|using|public|private|protected|virtual|override|static|const|constexpr|return|if|else|for|while|do|switch|case|default|break|continue|new|delete|try|catch|throw|nullptr|true|false|auto|this|sizeof|include',
    bash: 'if|then|else|elif|fi|for|while|do|done|case|esac|function|return|local|export|echo|cd|source|exit|read|set|unset',
    bat: 'if|else|for|in|do|call|set|echo|goto|exit|start|cd|copy|del|rd|md|shift|pause',
    sql: 'select|from|where|insert|into|values|update|set|delete|create|table|drop|alter|join|left|right|inner|outer|on|group|by|order|having|limit|offset|as|and|or|not|null|primary|key|foreign|references|index|distinct|union|count|sum|avg',
    php: 'function|return|if|else|elseif|for|foreach|while|do|switch|case|default|break|continue|class|new|public|private|protected|static|const|echo|print|include|require|try|catch|throw|null|true|false|array',
    rust: 'fn|let|mut|const|static|struct|enum|impl|trait|pub|use|mod|match|if|else|for|while|loop|return|break|continue|ref|self|Self|as|in|where|unsafe|async|await|Some|None|Ok|Err|true|false',
    csharp: 'public|private|protected|internal|class|interface|struct|enum|namespace|using|static|readonly|const|void|int|string|bool|double|float|var|new|return|if|else|for|foreach|while|switch|case|break|continue|try|catch|finally|throw|null|true|false|this|base',
    kotlin: 'fun|val|var|class|object|interface|if|else|for|while|do|when|return|break|continue|try|catch|finally|throw|package|import|private|public|internal|protected|override|open|data|null|true|false|this|it',
    swift: 'func|let|var|class|struct|enum|protocol|extension|if|else|guard|for|while|repeat|switch|case|default|return|break|continue|do|catch|throw|try|import|public|private|internal|static|self|Self|nil|true|false',
    lua: 'function|local|return|if|then|else|elseif|end|for|while|do|repeat|until|break|in|nil|true|false'
  };

  var hashLang = ['python', 'bash', 'yaml', 'toml', 'ini'];
  var reCache = {};

  function reFor(lang) {
    if (Object.prototype.hasOwnProperty.call(reCache, lang)) return reCache[lang];
    var kw = KEYWORDS[lang] || '';
    var parts = [];

    if (lang === 'bat') {
      parts.push('(?<c>\\bREM\\s[^\\n]*)');
    } else if (hashLang.indexOf(lang) >= 0) {
      parts.push('(?<c>#[^\\n]*)');
    } else {
      parts.push('(?<c>\\/\\/[^\\n]*)');
    }
    if (hashLang.indexOf(lang) < 0 && lang !== 'bat' && lang !== 'json') {
      parts.push('(?<bc>\\/\\*[\\s\\S]*?\\*\\/)');
    }
    parts.push('(?<s>"(?:\\\\.|[^"\\\\\\n])*")');
    parts.push('(?<s2>\'(?:\\\\.|[^\'\\\\\\n])*\')');
    if (lang === 'javascript' || lang === 'typescript' || lang === 'go' || lang === 'vue') {
      parts.push('(?<s3>`(?:\\\\.|[^`\\\\])*`)');
    }
    parts.push('(?<n>\\b\\d(?:[\\d_.]*\\d)?\\b)');
    if (kw) parts.push('(?<k>\\b(?:' + kw + ')\\b)');

    var re = new RegExp(parts.join('|'), 'g');
    reCache[lang] = re;
    return re;
  }

  function highlight(code, lang) {
    var re = reFor(lang);
    re.lastIndex = 0;
    var out = '';
    var last = 0;
    var m;
    while ((m = re.exec(code)) !== null) {
      if (m[0] === '') { re.lastIndex++; continue; }
      if (m.index > last) out += esc(code.slice(last, m.index));
      var g = m.groups || {};
      var cls = '';
      if (g.c || g.bc) cls = 'cm';
      else if (g.s || g.s2 || g.s3) cls = 'st';
      else if (g.n) cls = 'nu';
      else if (g.k) cls = 'kw';
      out += cls ? '<span class="' + cls + '">' + esc(m[0]) + '</span>' : esc(m[0]);
      last = m.index + m[0].length;
    }
    if (last < code.length) out += esc(code.slice(last));
    return out || '&nbsp;';
  }

  /* ---------------- 文件树 ---------------- */

  function fileIcon(name) {
    var ext = (name.split('.').pop() || '').toLowerCase();
    var map = {
      go: '🟦', py: '🐍', js: '🟨', ts: '🔷', jsx: '🟨', tsx: '🔷',
      java: '☕', c: '🔧', cpp: '🔧', h: '🔧', sh: '📜', bat: '📜',
      json: '🧾', yml: '🧾', yaml: '🧾', md: '📝', sql: '🗄️',
      html: '🌐', css: '🎨', vue: '💚', rs: '🦀'
    };
    return map[ext] || '📄';
  }

  function renderTree(nodes) {
    var root = $('tree');
    root.innerHTML = '';
    if (!nodes || !nodes.length) {
      root.innerHTML = '<div class="tree-empty">没有可显示的文件</div>';
      return;
    }
    var ul = document.createElement('ul');
    nodes.forEach(function (n) { ul.appendChild(treeItem(n)); });
    root.appendChild(ul);
  }

  function treeItem(node) {
    var li = document.createElement('li');
    if (node.dir) {
      var head = document.createElement('div');
      head.className = 'node dir';
      head.innerHTML = '<span class="caret">▸</span><span class="ico">📁</span>' + esc(node.name);
      var child = document.createElement('ul');
      child.hidden = true;
      (node.children || []).forEach(function (c) { child.appendChild(treeItem(c)); });
      head.addEventListener('click', function () {
        child.hidden = !child.hidden;
        head.classList.toggle('open', !child.hidden);
      });
      li.appendChild(head);
      li.appendChild(child);
    } else {
      var f = document.createElement('div');
      f.className = 'node file';
      f.title = node.path;
      f.innerHTML = '<span class="ico">' + fileIcon(node.name) + '</span>' + esc(node.name);
      f.addEventListener('click', function () { openFile(node.path, f); });
      li.appendChild(f);
    }
    return li;
  }

  /* ---------------- 打开与渲染 ---------------- */

  function closeES() {
    if (state.es) {
      state.es.close();
      state.es = null;
    }
  }

  async function openFile(p, el) {
    if (!state.pid) return;
    closeES();
    // 每次打开记一个代次号：连点 A、B 时，A 的慢响应回来会被丢弃，
    // 否则代码区是 A、state.path 是 B，字幕会贴到错的代码上。
    var seq = ++state.openSeq;
    var nodes = document.querySelectorAll('.node.file');
    for (var i = 0; i < nodes.length; i++) nodes[i].classList.remove('active');
    if (el) el.classList.add('active');

    $('empty').hidden = true;
    $('code').hidden = false;
    // 加载期间不能给「重新翻译」：此时 state.path 还是上一个文件，点一下会白烧一次。
    $('btnRetry').hidden = true;
    $('code').innerHTML = '<div class="tree-empty">读取中…</div>';

    try {
      var res = await api('/api/file?pid=' + enc(state.pid) + '&path=' + enc(p));
      if (seq !== state.openSeq) return;
      state.path = p;
      renderFile(res);
    } catch (e) {
      if (seq !== state.openSeq) return;
      // 打开失败不能留下半截状态：旧行的 DOM 已经被清空，
      // 再按旧 state.path 重译只会把字幕写进已经不在页面上的行。
      state.path = null;
      state.lines = [];
      state.rowIndex = {};
      state.total = 0;
      state.done = 0;
      state.failCount = 0;
      state.partialLines = 0;
      hideProgress();
      $('btnRetry').hidden = true;
      $('code').innerHTML = '<div class="tree-empty">打开失败：' + esc(e.message) + '</div>';
      if (/过期|expired/i.test(e.message)) {
        // 走 /api/file 的过期路径与服务端 SSE 的 expired 分支保持同一收场：
        // 清 pid、清树、回到空态并弹提示，不能只留一句 toast 让人继续点空。
        state.pid = null;
        state.archView = false;
        state.arch = null;
        state.labels = null;
        $('arch').hidden = true;
        $('btnArch').hidden = true;
        $('btnArch').classList.remove('on');
        $('code').hidden = true;
        $('empty').hidden = false;
        renderTree([]);
        if ($('fileCount')) $('fileCount').textContent = '';
        showNotice('会话已过期', '内存里的项目快照已被回收，请重新拖入文件。');
        return;
      }
      toast('打开失败：' + e.message);
    }
  }

  function renderFile(res) {
    if (state.archView) {
      state.archView = false;
      $('btnArch').classList.remove('on');
      $('arch').hidden = true;
      $('code').hidden = false;
    }
    state.lines = res.code || [];
    state.lang = res.language || 'text';
    state.rowIndex = {};
    state.total = 0;
    state.done = 0;
    state.failCount = 0;

    var frag = document.createDocumentFragment();
    for (var i = 0; i < state.lines.length; i++) {
      var row = rowEl(i + 1, state.lines[i]);
      state.rowIndex[i + 1] = row;
      frag.appendChild(row);
    }
    var code = $('code');
    code.innerHTML = '';
    code.appendChild(frag);
    code.scrollTop = 0;
    $('btnRetry').hidden = false;

    if (res.cached && res.subs && res.subs.length === state.lines.length) {
      res.subs.forEach(applySub);
      hideProgress();
      toast('已命中本地缓存，0 消耗');
      return;
    }
    startTranslate(false);
  }

  function rowEl(n, text) {
    var row = document.createElement('div');
    row.className = 'row';
    row.setAttribute('data-line', String(n));
    row.innerHTML =
      '<div class="cl"><span class="ln">' + n + '</span>' +
      '<span class="cd">' + highlight(text, state.lang) + '</span></div>' +
      '<div class="sl"></div>';
    return row;
  }

  function applySub(s) {
    if (!s || typeof s.line !== 'number') return;
    var row = state.rowIndex[s.line];
    if (!row) return;

    var sl = row.lastElementChild;
    var risk = s.risk || 'none';
    row.classList.toggle('risk-danger', risk === 'danger');
    row.classList.toggle('risk-warn', risk === 'warn');

    var zh = s.zh || '';
    var reason = s.risk_reason || '';
    if (!zh && risk === 'none') {
      row.classList.remove('has-sub');
      sl.innerHTML = '';
      return;
    }
    row.classList.add('has-sub');

    var html = '';
    if (risk === 'danger') html += '<span class="tag danger">⚠️ 高危操作</span>';
    else if (risk === 'warn') html += '<span class="tag warn">⚡ 注意</span>';
    if (zh) html += '<span class="zh">' + esc(zh) + '</span>';
    if (reason) html += '<span class="reason">' + esc(reason) + '</span>';
    sl.innerHTML = html;
  }

  /* ---------------- 翻译流 ---------------- */

  function startTranslate(force) {
    closeES();
    // 上一次留下的灰条必须先清掉：本次若全对齐，留着黄底就是误报。
    var stale = document.querySelectorAll('.row.partial');
    for (var i = 0; i < stale.length; i++) stale[i].classList.remove('partial');
    if (!state.pid || !state.path) return;

    var url = '/api/translate?pid=' + enc(state.pid) + '&path=' + enc(state.path) + (force ? '&force=1' : '');
    var es = new EventSource(url);
    state.es = es;
    var gen = ++state.gen;
    state.failCount = 0;
    $('bar').classList.remove('bad');
    setProgress(0, 1);

    es.addEventListener('meta', function (e) {
      if (state.es !== es) return;
      var d = JSON.parse(e.data);
      state.total = d.batches || 1;
      state.done = 0;
      state.failCount = 0;
      state.partialLines = 0;
      setProgress(0, state.total);
    });

    es.addEventListener('batch', function (e) {
      if (state.es !== es) return;
      var d = JSON.parse(e.data);
      (d.lines || []).forEach(applySub);
      if (d.partial) {
        // 这批行号没对全：整批灰显提示「可能错位」，不要让用户当成正常字幕读。
        for (var ln = d.from; ln <= d.to; ln++) {
          var r = state.rowIndex[ln];
          if (r) r.classList.add('partial');
        }
      }
      state.done++;
      setProgress(state.done, state.total, state.failCount);
    });

    es.addEventListener('partial', function (e) {
      if (state.es !== es) return;
      var d = JSON.parse(e.data);
      state.partialLines += (d.missing || 0);
    });

    es.addEventListener('fail', function (e) {
      if (state.es !== es) return;
      var d = JSON.parse(e.data);
      state.failCount++;
      toast('第 ' + d.from + '–' + d.to + ' 行翻译失败：' + d.message);
    });

    es.addEventListener('done', function (e) {
      if (state.es !== es) return;
      var d = JSON.parse(e.data);
      closeES();
      if (d.expired) {
        // 会话被回收：留着旧 pid/path 只会让「重新翻译」一直打空气。
        state.pid = null;
        state.path = null;
        state.lines = [];
        state.rowIndex = {};
        state.total = 0;
        state.done = 0;
        state.failCount = 0;
        state.partialLines = 0;
        hideProgress();
        $('btnRetry').hidden = true;
        // 旧代码画面也要收掉：否则关掉弹窗后，用户看到的是一份没有字幕的旧文件。
        $('code').innerHTML = '';
        $('code').hidden = true;
        $('empty').hidden = false;
        renderTree([]);
        if ($('fileCount')) $('fileCount').textContent = '';
        showNotice('会话已过期', '内存里的项目快照已被回收，请重新拖入文件。');
        return;
      }
      var partial = d.missing || state.partialLines || 0;
      if (state.failCount > 0) {
        // 有批次失败就不能显示“翻译完成”：否则用户以为空白行本来就没有字幕。
        $('progress').hidden = false;
        $('bar').style.width = '100%';
        $('bar').classList.add('bad');
        $('ptext').textContent = '完成，但 ' + state.failCount + ' 批失败，请点「重新翻译」';
      } else if (partial > 0) {
        // 行号没全对上：显示出来了，但没写缓存，下次打开还得重译，必须讲清楚。
        $('progress').hidden = false;
        $('bar').style.width = '100%';
        $('bar').classList.add('bad');
        $('ptext').textContent = '有 ' + partial + ' 行没对齐，本次不写缓存';
      } else if (d.all_empty) {
        // 模型对每一行都回了空字幕：文件本身是空行/纯结构符号，别让用户以为翻译坏了。
        $('progress').hidden = false;
        $('bar').style.width = '100%';
        $('ptext').textContent = '模型对每一行都返回了空字幕（文件可能全是空行/结构符号），本次未写缓存';
      } else {
        setProgress(state.total, state.total, 0);
      }
      // 计时器认代次：只有“我这代结束了、且没有更新的翻译在跑”才收进度条。
      setTimeout(function () {
        if (state.gen === gen && state.es === null) hideProgress();
      }, partial > 0 || state.failCount > 0 || d.all_empty ? 6000 : 1400);
      if (d.cache_error) toast('字幕已显示，但缓存写入失败，下次打开会重新翻译');
      if (d.cached) toast('已命中本地缓存，0 消耗');
    });

    es.onerror = function () {
      if (state.es !== es) return;
      closeES();
      hideProgress();
      toast('翻译连接中断，可点“重新翻译”重试');
    };
  }

  function setProgress(done, total, fails) {
    var box = $('progress');
    box.hidden = false;
    var pct = total > 0 ? Math.min(100, Math.round(done / total * 100)) : 0;
    $('bar').style.width = pct + '%';
    var f = fails || 0;
    $('ptext').textContent = done >= total && total > 0
      ? (f > 0 ? '完成，但 ' + f + ' 批失败' : '翻译完成 ' + total + '/' + total)
      : '翻译中 ' + done + '/' + total + ' 批' + (f > 0 ? '（' + f + ' 批失败）' : '');
  }

  function hideProgress() {
    $('progress').hidden = true;
    $('bar').style.width = '0%';
  }

  /* ---------------- 导入 ---------------- */

  var SKIP_DIRS = ['.git', '.svn', 'node_modules', '__pycache__', 'dist', 'build', 'target', 'vendor', '.idea', '.vscode', 'venv', '.venv'];

  function walkEntry(entry, prefix, out) {
    return new Promise(function (resolve) {
      if (!entry) return resolve();
      if (entry.isFile) {
        entry.file(function (f) { out.push({ path: prefix + entry.name, file: f }); resolve(); }, function () { resolve(); });
        return;
      }
      if (entry.isDirectory) {
        if (SKIP_DIRS.indexOf(entry.name) >= 0) return resolve();
        var reader = entry.createReader();
        var all = [];
        var readBatch = function () {
          reader.readEntries(function (ents) {
            if (!ents.length) {
              var i = 0;
              var next = function () {
                if (i >= all.length) return resolve();
                walkEntry(all[i++], prefix + entry.name + '/', out).then(next, next);
              };
              return next();
            }
            all = all.concat(Array.prototype.slice.call(ents));
            readBatch();
          }, function () { resolve(); });
        };
        readBatch();
        return;
      }
      resolve();
    });
  }

  async function filesFromDrop(dt) {
    var out = [];
    var items = dt.items;
    if (items && items.length && items[0].webkitGetAsEntry) {
      var entries = [];
      for (var i = 0; i < items.length; i++) {
        var en = items[i].webkitGetAsEntry && items[i].webkitGetAsEntry();
        if (en) entries.push(en);
      }
      for (var j = 0; j < entries.length; j++) {
        await walkEntry(entries[j], '', out);
      }
      return out;
    }
    var files = dt.files;
    for (var k = 0; k < files.length; k++) {
      out.push({ path: files[k].name, file: files[k] });
    }
    return out;
  }

  async function upload(entries) {
    if (!entries || !entries.length) return;
    if (!state.configured) {
      state.pendingEntries = entries;
      openModal('modalKey');
      toast('请先填写 API 密钥，填完会自动继续翻译');
      return;
    }

    // 换项目先收掉上一条流与旧画面：否则旧 SSE 的批次会落到即将被替换的旧行上。
    closeES();
    state.path = null;
    state.lines = [];
    state.rowIndex = {};
    state.total = 0;
    state.done = 0;
    state.failCount = 0;
    state.partialLines = 0;
    hideProgress();

    var fd = new FormData();
    entries.forEach(function (e) {
      fd.append('file', e.file, encodeURIComponent(e.path));
    });

    toast('正在导入 ' + entries.length + ' 个文件…');
    try {
      var res = await api('/api/upload', { method: 'POST', body: fd });
      state.pid = res.pid;
      renderTree(res.tree || []);
      $('fileCount').textContent = res.file_count + ' 个文件';
      if (!res.file_count) {
        // 没有可读文件就回到空态，别把上一个项目的代码留在屏幕上。
        $('code').innerHTML = '';
        $('code').hidden = true;
        $('empty').hidden = false;
        $('btnRetry').hidden = true;
        showNotice('没有可读文件', '已自动过滤 .git、node_modules、二进制文件与超大文件，请换一个代码目录试试。');
        return;
      }
      toast('已导入 ' + res.file_count + ' 个文件' + (res.skipped ? '，跳过 ' + res.skipped + ' 个' : ''));
      if (res.first_path) openFile(res.first_path);
      loadArch(state.pid);
      $('btnArch').hidden = false;
    } catch (e) {
      showNotice('导入失败', e.message);
    }
  }

  /* ---------------- 架构图 ---------------- */

  async function loadArch(pid) {
    state.arch = null;
    state.labels = null;
    try {
      var r = await api('/api/arch?pid=' + enc(pid));
      state.arch = r.graph || null;
      state.labels = r.labels || null;
      if (state.archView) renderArch();
    } catch (e) {
      // 结构图是增值功能，拉取失败不能打断正常阅读
    }
  }

  function toggleArch() {
    state.archView = !state.archView;
    $('btnArch').classList.toggle('on', state.archView);
    $('arch').hidden = !state.archView;
    if (state.archView) {
      $('code').hidden = true;
      $('empty').hidden = true;
      renderArch();
    } else {
      $('arch').hidden = true;
      $('code').hidden = !state.path;
      $('empty').hidden = !!state.path;
    }
  }

  function archNode(id) {
    if (!state.arch) return null;
    for (var i = 0; i < state.arch.nodes.length; i++) {
      if (state.arch.nodes[i].id === id) return state.arch.nodes[i];
    }
    return null;
  }

  // 依赖层数：被依赖的在下层，用它的在上层
  function archDepth(g) {
    var depth = {};
    g.nodes.forEach(function (n) { depth[n.id] = 0; });
    for (var pass = 0; pass < g.nodes.length; pass++) {
      var changed = false;
      g.nodes.forEach(function (n) {
        (n.deps || []).forEach(function (d) {
          if (depth[d] !== undefined && depth[d] + 1 > depth[n.id]) {
            depth[n.id] = depth[d] + 1;
            changed = true;
          }
        });
      });
      if (!changed) break;
    }
    return depth;
  }

  function archOrder() {
    if (state.labels && state.labels.order && state.labels.order.length) {
      return state.labels.order.filter(function (id) { return !!archNode(id); });
    }
    var out = [];
    (state.arch.entry || []).forEach(function (id) { if (archNode(id)) out.push(id); });
    var depth = archDepth(state.arch);
    state.arch.nodes.slice().sort(function (a, b) { return depth[b.id] - depth[a.id]; })
      .forEach(function (n) { if (out.indexOf(n.id) < 0 && out.length < 5) out.push(n.id); });
    return out.slice(0, 5);
  }

  function renderArch() {
    var box = $('arch');
    box.innerHTML = '';
    var g = state.arch;
    if (!g || !g.nodes || !g.nodes.length) {
      box.innerHTML = '<div class="tree-empty">还没有可分析的项目，先拖入代码文件夹。</div>';
      return;
    }

    var head = document.createElement('div');
    head.className = 'arch-head';
    var intro = (state.labels && state.labels.intro) ||
      (state.archMode === 'tree'
        ? '按目录分层的树：展开方块看子目录，虚线箭头表示「跨目录用到谁」。点方块看它有哪些文件。'
        : '按目录画的结构图：箭头表示「谁用到谁」，最左边是底层，右边是上层。点方框看它有哪些文件。');
    var p = document.createElement('p');
    p.className = 'arch-intro';
    p.textContent = intro;
    head.appendChild(p);

    var modes = document.createElement('div');
    modes.className = 'arch-modes';
    [['layered', '分层'], ['tree', '树状']].forEach(function (m) {
      var mb = document.createElement('button');
      mb.className = 'chip' + (state.archMode === m[0] ? ' on' : '');
      mb.textContent = m[1];
      mb.addEventListener('click', function () {
        if (state.archMode === m[0]) return;
        state.archMode = m[0];
        renderArch();
      });
      modes.appendChild(mb);
    });
    head.appendChild(modes);

    var order = archOrder();
    if (order.length) {
      var bar = document.createElement('div');
      bar.className = 'arch-order';
      var lab = document.createElement('span');
      lab.textContent = '建议顺序：';
      bar.appendChild(lab);
      order.forEach(function (id, i) {
        var n = archNode(id);
        if (!n) return;
        var b = document.createElement('button');
        b.className = 'chip';
        b.textContent = (i + 1) + '. ' + n.name;
        b.addEventListener('click', function () { showArchFiles(n); });
        bar.appendChild(b);
      });
      head.appendChild(bar);
    }

    if (!state.labels) {
      var ai = document.createElement('button');
      ai.className = 'btn small';
      ai.textContent = '✨ 让 AI 写导读（会用一次 Token）';
      ai.addEventListener('click', requestLabels);
      head.appendChild(ai);
    }
    box.appendChild(head);

    if (state.archMode === 'tree') {
      drawArchTree(box, g);
      return;
    }

    var depth = archDepth(g);
    var rows = {};
    g.nodes.forEach(function (n) {
      var d = depth[n.id] || 0;
      (rows[d] = rows[d] || []).push(n);
    });

    var W = 176, H = 54, GX = 34, GY = 66, PAD = 24;
    var maxRow = 1;
    Object.keys(rows).forEach(function (k) { maxRow = Math.max(maxRow, rows[k].length); });
    var width = PAD * 2 + maxRow * W + (maxRow - 1) * GX;
    var height = PAD * 2 + (Object.keys(rows).length) * H + (Object.keys(rows).length - 1) * GY;

    var ns = 'http://www.w3.org/2000/svg';
    var svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('viewBox', '0 0 ' + width + ' ' + height);
    svg.setAttribute('width', String(width));
    svg.setAttribute('height', String(height));
    svg.setAttribute('class', 'arch-svg');

    var pos = {};
    Object.keys(rows).forEach(function (k) {
      var row = rows[k].slice().sort(function (a, b) { return a.name < b.name ? -1 : 1; });
      var total = row.length;
      row.forEach(function (n, i) {
        var x = PAD + i * (W + GX) + Math.max(0, (maxRow - total) * (W + GX) / 2);
        var y = PAD + Number(k) * (H + GY);
        pos[n.id] = { x: x, y: y };
      });
    });

    g.nodes.forEach(function (n) {
      (n.deps || []).forEach(function (d) {
        var a = pos[d], b = pos[n.id];
        if (!a || !b) return;
        var pathEl = document.createElementNS(ns, 'path');
        var x1 = a.x + W / 2, y1 = a.y + H, x2 = b.x + W / 2, y2 = b.y;
        pathEl.setAttribute('d', 'M' + x1 + ',' + y1 + ' C' + x1 + ',' + (y1 + 28) + ' ' + x2 + ',' + (y2 - 28) + ' ' + x2 + ',' + y2);
        pathEl.setAttribute('class', 'arch-edge');
        svg.appendChild(pathEl);
      });
    });

    g.nodes.forEach(function (n) {
      var pt = pos[n.id];
      if (!pt) return;
      var grp = document.createElementNS(ns, 'g');
      grp.setAttribute('class', 'arch-node' + (n.entry ? ' entry' : ''));
      grp.setAttribute('transform', 'translate(' + pt.x + ',' + pt.y + ')');

      var rect = document.createElementNS(ns, 'rect');
      rect.setAttribute('width', String(W));
      rect.setAttribute('height', String(H));
      rect.setAttribute('rx', '10');
      grp.appendChild(rect);

      var t1 = document.createElementNS(ns, 'text');
      t1.setAttribute('x', '12');
      t1.setAttribute('y', '20');
      t1.setAttribute('class', 'arch-name');
      t1.textContent = n.name.length > 14 ? n.name.slice(0, 13) + '…' : n.name;
      grp.appendChild(t1);

      var label = state.labels && state.labels.nodes && state.labels.nodes[n.id];
      var t2 = document.createElementNS(ns, 'text');
      t2.setAttribute('x', '12');
      t2.setAttribute('y', '38');
      t2.setAttribute('class', 'arch-sub');
      t2.textContent = label ? (label.length > 16 ? label.slice(0, 15) + '…' : label) : (n.files + ' 个文件');
      grp.appendChild(t2);

      var tip = document.createElementNS(ns, 'title');
      tip.textContent = n.name + '（' + n.files + ' 个文件）' + (label ? '：' + label : '');
      grp.appendChild(tip);

      grp.addEventListener('click', function () { showArchFiles(n); });
      svg.appendChild(grp);
    });

    var scroll = document.createElement('div');
    scroll.className = 'arch-scroll';
    scroll.appendChild(svg);
    box.appendChild(scroll);

    var list = document.createElement('div');
    list.className = 'arch-files';
    list.id = 'archFiles';
    box.appendChild(list);
  }

  function shortName(id) {
    var i = id.lastIndexOf('/');
    return i >= 0 ? id.slice(i + 1) : id;
  }

  function drawArchTree(box, g) {
    var byId = {}, roots = [];
    g.nodes.forEach(function (n) {
      byId[n.id] = { id: n.id, node: n, children: [] };
    });
    g.nodes.forEach(function (n) {
      if (n.id === '.') return;
      var parent = n.id.indexOf('/') >= 0 ? n.id.slice(0, n.id.lastIndexOf('/')) : '.';
      while (parent !== '.' && !byId[parent]) {
        var cut = parent.lastIndexOf('/');
        parent = cut >= 0 ? parent.slice(0, cut) : '.';
      }
      if (byId[parent] && parent !== n.id) byId[parent].children.push(byId[n.id]);
      else roots.push(byId[n.id]);
    });
    if (byId['.']) roots.unshift(byId['.']);

    function sortKids(t) {
      t.children.sort(function (a, b) { return shortName(a.id) < shortName(b.id) ? -1 : 1; });
      t.children.forEach(sortKids);
    }
    roots.forEach(sortKids);

    var W = 168, H = 52, GX = 26, GY = 58, PAD = 22;
    var cursor = 0, placed = [], maxDepth = 0;
    function place(t, d) {
      t.depth = d;
      if (d > maxDepth) maxDepth = d;
      var kids = state.archCollapsed[t.id] ? [] : t.children;
      t.kids = kids;
      if (!kids.length) {
        t.x = cursor;
        cursor += W + GX;
      } else {
        kids.forEach(function (c) { place(c, d + 1); });
        t.x = (kids[0].x + kids[kids.length - 1].x) / 2;
      }
      t.y = PAD + d * (H + GY);
      placed.push(t);
    }
    roots.forEach(function (r) { place(r, 0); });

    var width = Math.max(cursor - GX, W) + PAD * 2;
    var height = PAD * 2 + (maxDepth + 1) * H + maxDepth * GY;
    var ns = 'http://www.w3.org/2000/svg';
    var svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('viewBox', '0 0 ' + width + ' ' + height);
    svg.setAttribute('width', String(width));
    svg.setAttribute('height', String(height));
    svg.setAttribute('class', 'arch-svg');

    var defs = document.createElementNS(ns, 'defs');
    var marker = document.createElementNS(ns, 'marker');
    marker.setAttribute('id', 'archArrow');
    marker.setAttribute('viewBox', '0 0 10 10');
    marker.setAttribute('refX', '9');
    marker.setAttribute('refY', '5');
    marker.setAttribute('markerWidth', '6');
    marker.setAttribute('markerHeight', '6');
    marker.setAttribute('orient', 'auto-start-reverse');
    var mp = document.createElementNS(ns, 'path');
    mp.setAttribute('d', 'M0,0 L10,5 L0,10 z');
    mp.setAttribute('fill', '#8b5cf6');
    marker.appendChild(mp);
    defs.appendChild(marker);
    svg.appendChild(defs);

    // 先画父子连接线，再画跨目录依赖，最后压方块
    placed.forEach(function (t) {
      t.kids.forEach(function (c) {
        var pathEl = document.createElementNS(ns, 'path');
        var x = t.x + W / 2, y = t.y + H;
        var cx = c.x + W / 2, cy = c.y;
        pathEl.setAttribute('d', 'M' + x + ',' + y + ' L' + x + ',' + (y + GY / 2) + ' L' + cx + ',' + (y + GY / 2) + ' L' + cx + ',' + cy);
        pathEl.setAttribute('class', 'arch-link');
        svg.appendChild(pathEl);
      });
    });

    var visible = {};
    placed.forEach(function (t) { visible[t.id] = t; });

    var dipSeq = 0;
    placed.forEach(function (t) {
      (t.node.deps || []).forEach(function (d) {
        var tgt = visible[d];
        if (!tgt || tgt.id === t.id) return;
        var x1 = t.x + W / 2, x2 = tgt.x + W / 2;
        var dd = '';
        if (t.y === tgt.y) {
          // 同一行：走方块下面的走线槽，逐条错开深度，避免几条线糊成一根
          var dip = t.y + H + 12 + (dipSeq++ % 4) * 7;
          dd = 'M' + x1 + ',' + (t.y + H) + ' L' + x1 + ',' + dip + ' L' + x2 + ',' + dip + ' L' + x2 + ',' + (tgt.y + H);
        } else if (tgt.y > t.y) {
          var mid = tgt.y - GY / 2;
          dd = 'M' + x1 + ',' + (t.y + H) + ' L' + x1 + ',' + mid + ' L' + x2 + ',' + mid + ' L' + x2 + ',' + tgt.y;
        } else {
          var mid2 = t.y + H + GY / 2;
          dd = 'M' + x1 + ',' + (t.y + H) + ' L' + x1 + ',' + mid2 + ' L' + x2 + ',' + mid2 + ' L' + x2 + ',' + (tgt.y + H);
        }
        var pathEl = document.createElementNS(ns, 'path');
        pathEl.setAttribute('d', dd);
        pathEl.setAttribute('class', 'arch-dep');
        pathEl.setAttribute('marker-end', 'url(#archArrow)');
        svg.appendChild(pathEl);
      });
    });

    placed.forEach(function (t) {
      var n = t.node;
      var grp = document.createElementNS(ns, 'g');
      grp.setAttribute('class', 'arch-node' + (n.entry ? ' entry' : ''));
      grp.setAttribute('transform', 'translate(' + t.x + ',' + t.y + ')');

      var rect = document.createElementNS(ns, 'rect');
      rect.setAttribute('width', String(W));
      rect.setAttribute('height', String(H));
      rect.setAttribute('rx', '10');
      grp.appendChild(rect);

      var nm = n.id === '.' ? '项目根' : shortName(n.id);
      var t1 = document.createElementNS(ns, 'text');
      t1.setAttribute('x', '12');
      t1.setAttribute('y', '20');
      t1.setAttribute('class', 'arch-name');
      t1.textContent = nm.length > 13 ? nm.slice(0, 12) + '…' : nm;
      grp.appendChild(t1);

      var label = state.labels && state.labels.nodes && state.labels.nodes[n.id];
      var t2 = document.createElementNS(ns, 'text');
      t2.setAttribute('x', '12');
      t2.setAttribute('y', '38');
      t2.setAttribute('class', 'arch-sub');
      t2.textContent = label ? (label.length > 15 ? label.slice(0, 14) + '…' : label) : (n.files + ' 个文件');
      grp.appendChild(t2);

      if (t.children.length) {
        var tg = document.createElementNS(ns, 'text');
        tg.setAttribute('x', String(W - 16));
        tg.setAttribute('y', '22');
        tg.setAttribute('class', 'arch-toggle');
        tg.textContent = state.archCollapsed[t.id] ? '＋' : '－';
        tg.addEventListener('click', function (e) {
          e.stopPropagation();
          state.archCollapsed[t.id] = !state.archCollapsed[t.id];
          renderArch();
        });
        grp.appendChild(tg);
      }

      var tip = document.createElementNS(ns, 'title');
      tip.textContent = n.id + '（' + n.files + ' 个文件）' + (label ? '：' + label : '');
      grp.appendChild(tip);

      grp.addEventListener('click', function () { showArchFiles(n); });
      svg.appendChild(grp);
    });

    var scroll = document.createElement('div');
    scroll.className = 'arch-scroll';
    scroll.appendChild(svg);
    box.appendChild(scroll);

    var list = document.createElement('div');
    list.className = 'arch-files';
    list.id = 'archFiles';
    box.appendChild(list);
  }

  function showArchFiles(n) {
    var box = $('archFiles');
    if (!box) return;
    box.innerHTML = '';
    var title = document.createElement('div');
    title.className = 'arch-files-head';
    title.textContent = n.name + ' · ' + n.files + ' 个文件';
    box.appendChild(title);
    var paths = n.paths || [];
    if (!paths.length) {
      var none = document.createElement('div');
      none.className = 'tree-empty';
      none.textContent = '这个节点下没有可打开的文件';
      box.appendChild(none);
      return;
    }
    paths.forEach(function (p) {
      var b = document.createElement('button');
      b.className = 'arch-file';
      b.textContent = p;
      b.title = '点击打开并翻译这个文件';
      b.addEventListener('click', function () {
        toggleArch();
        openFile(p, null);
      });
      box.appendChild(b);
    });
  }

  async function requestLabels() {
    if (!state.pid) return;
    if (!state.configured) {
      openModal('modalKey');
      toast('先填 API 密钥，才能让 AI 写导读');
      return;
    }
    toast('AI 正在读项目结构，稍等十几秒…');
    try {
      var l = await api('/api/arch/labels', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ pid: state.pid })
      });
      state.labels = l;
      renderArch();
      toast('导读已生成');
    } catch (e) {
      toast('导读生成失败：' + e.message);
    }
  }

  /* ---------------- 设置面板 ---------------- */

  var dragDepth = 0;

  function openModal(id) {
    $('overlay').hidden = false;
    $(id).hidden = false;
  }

  function closeModal(id) {
    $(id).hidden = true;
    var anyOpen = ['modalKey', 'modalNotice'].some(function (k) { return !$(k).hidden; });
    if (!anyOpen) $('overlay').hidden = true;
  }

  function fillProviderOptions() {
    var sel = $('fProvider');
    sel.innerHTML = '';
    state.providers.forEach(function (p) {
      var o = document.createElement('option');
      o.value = p.id;
      o.textContent = p.name;
      sel.appendChild(o);
    });
  }

  function applyProvider(id) {
    var p = state.providers.filter(function (x) { return x.id === id; })[0];
    if (!p) return;
    if (p.base_url) {
      $('fBase').value = p.base_url;
    } else {
      // 自定义：把上一家的地址与模型清空，避免“provider=custom 但填着 deepseek 地址”的混合配置。
      $('fBase').value = '';
      $('fModel').value = '';
    }
    $('fHint').textContent = p.hint || '';
    var dl = $('modelList');
    dl.innerHTML = '';
    (p.models || []).forEach(function (m) {
      var o = document.createElement('option');
      o.value = m;
      dl.appendChild(o);
    });
    if (p.models && p.models.length) $('fModel').value = p.models[0];
  }

  function formBody() {
    return {
      provider: $('fProvider').value,
      base_url: $('fBase').value.trim(),
      model: $('fModel').value.trim(),
      api_key: $('fKey').value.trim(),
      tone: $('fTone').value
    };
  }

  async function boot() {
    try {
      var st = await api('/api/state');
      state.providers = st.providers || [];
      state.settings = st.settings || {};
      state.configured = !!st.configured;
      state.keyMasked = state.settings.key_masked || '';

      fillProviderOptions();
      var pid = state.settings.provider || 'deepseek';
      $('fProvider').value = pid;
      applyProvider(pid);
      if (state.settings.base_url) $('fBase').value = state.settings.base_url;
      if (state.settings.model) $('fModel').value = state.settings.model;
      if (state.keyMasked) $('fKey').placeholder = state.keyMasked + '（已保存，留空则不变）';
      if (state.settings.tone) $('fTone').value = state.settings.tone;
    } catch (e) {
      toast('初始化失败：' + e.message);
    }
  }

  /* ---------------- 事件绑定 ---------------- */

  function bind() {
    $('btnKey').addEventListener('click', function () { openModal('modalKey'); });
    document.querySelectorAll('[data-close]').forEach(function (b) {
      b.addEventListener('click', function () { closeModal(b.getAttribute('data-close')); });
    });
    $('overlay').addEventListener('click', function () {
      closeModal('modalKey');
      closeModal('modalNotice');
    });
    $('btnNoticeOk').addEventListener('click', function () { closeModal('modalNotice'); });

    $('fProvider').addEventListener('change', function () { applyProvider(this.value); });

    $('btnEye').addEventListener('click', function () {
      var k = $('fKey');
      k.type = k.type === 'password' ? 'text' : 'password';
    });

    $('btnTest').addEventListener('click', async function () {
      var line = $('testline');
      var btn = $('btnTest');
      line.className = 'testline pending';
      line.textContent = '正在连接…';
      btn.disabled = true;
      try {
        var r = await api('/api/test', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(formBody())
        });
        if (r.ok) {
          line.className = 'testline ok';
          line.textContent = '● 连接成功 · 延迟 ' + r.latency_ms + 'ms · 模型 ' + r.model;
        } else {
          line.className = 'testline bad';
          line.textContent = '● ' + r.message;
        }
      } catch (e) {
        line.className = 'testline bad';
        line.textContent = '● ' + e.message;
      } finally {
        btn.disabled = false;
      }
    });

    $('btnModels').addEventListener('click', async function () {
      var line = $('testline');
      line.className = 'testline pending';
      line.textContent = '正在拉取模型列表…';
      try {
        var r = await api('/api/models', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(formBody())
        });
        var dl = $('modelList');
        dl.innerHTML = '';
        (r.models || []).forEach(function (m) {
          var o = document.createElement('option');
          o.value = m;
          dl.appendChild(o);
        });
        line.className = 'testline ok';
        line.textContent = '● 拉到 ' + (r.models || []).length + ' 个模型，点模型输入框可下拉选择';
      } catch (e) {
        line.className = 'testline bad';
        line.textContent = '● 拉取失败（可直接手动输入模型名）：' + e.message;
      }
    });

    $('btnSave').addEventListener('click', async function () {
      var body = formBody();
      var oldTone = state.settings.tone || 'plain';
      if (!body.api_key && !state.configured && !state.keyMasked) {
        $('testline').className = 'testline bad';
        $('testline').textContent = '● 请先填写 API Key';
        $('fKey').focus();
        return;
      }
      try {
        await api('/api/config', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body)
        });
        state.configured = true;
        state.keyMasked = body.api_key ? '••••••••' : state.keyMasked;
        state.settings.tone = body.tone;
        closeModal('modalKey');
        toast(body.tone !== oldTone ? '已保存：换了风格，重新翻译才会变过来' : '已保存');
        if (state.pendingEntries) {
          var pending = state.pendingEntries;
          state.pendingEntries = null;
          upload(pending);
        }
      } catch (e) {
        $('testline').className = 'testline bad';
        $('testline').textContent = '● 保存失败：' + e.message;
      }
    });

    $('btnCC').addEventListener('click', function () {
      state.cc = !state.cc;
      document.body.classList.toggle('cc-off', !state.cc);
      this.classList.toggle('on', state.cc);
      this.textContent = 'CC 双语字幕：' + (state.cc ? '开启' : '隐藏');
    });

    $('btnRisk').addEventListener('click', function () {
      state.riskOnly = !state.riskOnly;
      this.classList.toggle('on', state.riskOnly);
      $('viewer').classList.toggle('risk-only', state.riskOnly);
      if (state.riskOnly) {
        var hit = $('code').querySelectorAll('.row.risk-danger, .row.risk-warn').length;
        toast(hit ? '当前文件有 ' + hit + ' 处风险行' : '当前文件没有发现风险行');
      }
    });

    $('btnArch').addEventListener('click', toggleArch);

    $('btnRetry').addEventListener('click', function () {
      if (!state.path) return;
      startTranslate(true);
    });

    $('btnPickFile').addEventListener('click', function () { $('filePicker').click(); });
    $('btnPickDir').addEventListener('click', function () { $('dirPicker').click(); });

    $('filePicker').addEventListener('change', function () {
      var out = [];
      for (var i = 0; i < this.files.length; i++) {
        out.push({ path: this.files[i].name, file: this.files[i] });
      }
      upload(out);
      this.value = '';
    });

    $('dirPicker').addEventListener('change', function () {
      var out = [];
      for (var i = 0; i < this.files.length; i++) {
        var f = this.files[i];
        out.push({ path: f.webkitRelativePath || f.name, file: f });
      }
      upload(out);
      this.value = '';
    });

    window.addEventListener('dragenter', function (e) {
      e.preventDefault();
      dragDepth++;
      $('dropzone').classList.add('on');
    });
    window.addEventListener('dragover', function (e) { e.preventDefault(); });
    window.addEventListener('dragleave', function (e) {
      e.preventDefault();
      dragDepth--;
      if (dragDepth <= 0) { dragDepth = 0; $('dropzone').classList.remove('on'); }
    });
    window.addEventListener('drop', async function (e) {
      e.preventDefault();
      dragDepth = 0;
      $('dropzone').classList.remove('on');
      if (!e.dataTransfer) return;
      var entries = await filesFromDrop(e.dataTransfer);
      upload(entries);
    });
  }

  bind();
  boot();
})();
