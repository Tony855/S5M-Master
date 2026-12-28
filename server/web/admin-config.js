(function (root) {
  'use strict';

  // Pure, deliberately limited YAML text helpers for the node quick-settings editor.
  // This is not a general YAML parser and must not rewrite nested collections/tags.
  const createConfig = () => {
const yamlIndent = line => {
  const match = String(line || '').match(/^ */);
  return match ? match[0].length : 0;
};
// Parse only the simple scalar flow-sequence form used by Mihomo nameserver.
// Nested collections/tags are intentionally rejected instead of being rewritten
// by this lightweight editor.
const yamlSectionBounds = (lines, section) => {
  const start = lines.findIndex(line => new RegExp('^' + section + ':\\s*(?:#.*)?$').test(line));
  if (start < 0) return null;
  const sectionIndent = yamlIndent(lines[start]);
  let end = start + 1;
  while (end < lines.length) {
    const line = lines[end];
    if (line.trim() && !/^\s*#/.test(line) && yamlIndent(line) <= sectionIndent) break;
    end++;
  }
  return { start, end, sectionIndent };
};
const assertUniqueYamlSections = (lines, sections) => {
  for (const section of sections) {
    const count = lines.filter(line => new RegExp('^' + section + ':\\s*(?:#.*)?$').test(line)).length;
    if (count > 1) throw new Error('YAML 存在重复的顶层 ' + section + ' 配置块；请先重新加载原始 YAML 并检查');
  }
};
const yamlChildIndent = (lines, bounds) => {
  let childIndent = Infinity;
  for (let i = bounds.start + 1; i < bounds.end; i++) {
    const line = lines[i];
    if (!line.trim() || /^\s*#/.test(line)) continue;
    const indent = yamlIndent(line);
    if (indent > bounds.sectionIndent) childIndent = Math.min(childIndent, indent);
  }
  return Number.isFinite(childIndent) ? childIndent : bounds.sectionIndent + 2;
};
const findYamlChild = (lines, bounds, key) => {
  const childIndent = yamlChildIndent(lines, bounds);
  const keyPattern = new RegExp('^' + key + ':(?:\\s|$)');
  const index = lines.findIndex((line, i) =>
    i > bounds.start && i < bounds.end &&
    yamlIndent(line) === childIndent &&
    keyPattern.test(line.trim())
  );
  return { index, indent: index >= 0 ? yamlIndent(lines[index]) : childIndent };
};
const setYamlScalar = (yaml, section, key, value) => {
  const lines = String(yaml || '').split(/\r?\n/);
  const bounds = yamlSectionBounds(lines, section);
  if (!bounds) {
    if (lines.length && lines[lines.length - 1].trim()) lines.push('');
    lines.push(section + ':', '  ' + key + ': ' + value);
  } else {
    const child = findYamlChild(lines, bounds, key);
    if (child.index >= 0) {
      const original = lines[child.index];
      const inlineComment = original.match(/\s+#.*$/);
      lines[child.index] = ' '.repeat(child.indent) + key + ': ' + value + (inlineComment ? inlineComment[0] : '');
    }
    else lines.splice(bounds.start + 1, 0, ' '.repeat(child.indent) + key + ': ' + value);
  }
  return lines.join('\n');
};
const readYamlScalar = (yaml, section, key) => {
  const lines = String(yaml || '').split(/\r?\n/), bounds = yamlSectionBounds(lines, section);
  if (!bounds) return '';
  const child = findYamlChild(lines, bounds, key);
  return child.index >= 0
    ? lines[child.index].trim().slice(key.length + 1).split('#')[0].trim().replace(/^['"]|['"]$/g, '')
    : '';
};
const readYamlRootScalar = (yaml, key) => {
  const line = String(yaml || '').split(/\r?\n/).find(item =>
    item.trim() && !/^\s*#/.test(item) && yamlIndent(item) === 0 && new RegExp('^' + key + '\\s*:').test(item.trim())
  );
  return line ? line.trim().slice(key.length + 1).split('#')[0].trim().replace(/^['"]|['"]$/g, '') : '';
};
const setYamlRootScalar = (yaml, key, value) => {
  const lines = String(yaml || '').split(/\r?\n/);
  const index = lines.findIndex(item =>
    item.trim() && !/^\s*#/.test(item) && yamlIndent(item) === 0 && new RegExp('^' + key + '\\s*:').test(item.trim())
  );
  if (index >= 0) {
    const original = lines[index];
    const inlineComment = original.match(/\s+#.*$/);
    lines[index] = key + ': ' + value + (inlineComment ? inlineComment[0] : '');
  } else {
    lines.unshift(key + ': ' + value);
  }
  return lines.join('\n');
};

    return Object.freeze({ yamlIndent, yamlSectionBounds, assertUniqueYamlSections, yamlChildIndent, findYamlChild, setYamlScalar, readYamlScalar, readYamlRootScalar, setYamlRootScalar });
  };

  root.S5MAdminConfig = Object.freeze({ createConfig });
})(window);
