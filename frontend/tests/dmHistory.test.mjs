import test from 'node:test'
import assert from 'node:assert/strict'
import { mergeMessages, hasHistoryGap } from '../src/lib/dmHistory.ts'
const msg = (id, content = 'hello') => ({ id, content, sender_id: 'a', receiver_id: 'b', client_id: id, created_at: '' })
test('HTTP and socket delivery deduplicate and preserve bigint message order', () => {
  const messages = mergeMessages([msg('9007199254740993'), msg('2')], [msg('9007199254740992'), msg('2')])
  assert.deepEqual(messages.map(m => m.id), ['2', '9007199254740992', '9007199254740993'])
})
test('missed window restarts pagination while overlapping history stays intact', () => {
  assert.equal(hasHistoryGap([msg('2')], [msg('80')], true), true)
  assert.equal(hasHistoryGap([msg('2'), msg('81')], [msg('80'), msg('82')], true), false)
  assert.equal(hasHistoryGap([], [msg('80')], true), false)
  assert.equal(hasHistoryGap([msg('2')], [msg('80')], false), false)
})
