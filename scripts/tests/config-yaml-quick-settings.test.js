'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const source = fs.readFileSync('server/web/app.js', 'utf8');
const parser = source.match(/const parseYamlFlowSequence = value => \{[\s\S]*?\n    \};/);
const comment = source.match(/const yamlInlineCommentIndex = line => \{[\s\S]*?\n    \};/);
assert.ok(parser, 'flow sequence parser must exist');
assert.ok(comment, 'YAML inline comment scanner must exist');

const context = {};
vm.runInNewContext(parser[0] + '\nthis.parseYamlFlowSequence = parseYamlFlowSequence;\n' +
  comment[0] + '\nthis.yamlInlineCommentIndex = yamlInlineCommentIndex;', context);
const parse = context.parseYamlFlowSequence;
const commentAt = context.yamlInlineCommentIndex;

assert.deepEqual(Array.from(parse('[1.1.1.1, 8.8.8.8]')), ['1.1.1.1', '8.8.8.8']);
assert.deepEqual(Array.from(parse('[1.1.1.1, "https://dns.example/dns-query", \'tls://dns.example\']')),
  ['1.1.1.1', 'https://dns.example/dns-query', 'tls://dns.example']);
assert.deepEqual(Array.from(parse("['dns#one', 'dns''two']")), ['dns#one', "dns'two"]);
assert.deepEqual(Array.from(parse('[]')), []);
assert.equal(parse('nameserver: 1.1.1.1'), null);
assert.throws(() => parse('[1.1.1.1, {bad: value}]'), /不支持嵌套结构/);
assert.throws(() => parse('["unterminated]'), /未闭合引号/);
const commentLine = '  nameserver: ["https://dns.example/#path"] # keep this';
assert.equal(commentAt(commentLine), commentLine.lastIndexOf(' #'));
assert.equal(commentAt('nameserver: [dns#fragment]'), -1);

console.log('PASS config YAML quick settings regression tests');
