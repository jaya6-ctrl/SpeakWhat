import test from 'node:test'
import assert from 'node:assert/strict'
import { VoiceStatsSampler } from '../src/lib/voiceStats.ts'
const report = (time,bytes,packets,lost=0) => [{key:'track-a',rows:[{id:'in',type:'inbound-rtp',kind:'audio',timestamp:time,bytesReceived:bytes,packetsReceived:packets,packetsLost:lost,jitter:.01}]}]
test('audio rates and interval loss use deltas, not lifetime averages', () => {
 const sampler = new VoiceStatsSampler()
 assert.equal(sampler.sample(report(1000,1000,100,10)).download,null)
 const next=sampler.sample(report(4000,10000,199,11))
 assert.equal(next.download,24)
 assert.equal(next.loss,1)
 assert.equal(next.jitter,10)
 assert.equal(next.rtt,null)
 assert.equal(next.totalBytes,10000)
})
test('empty and reset counters never fabricate healthy latency or negative traffic', () => {
 const sampler=new VoiceStatsSampler()
 assert.equal(sampler.sample([]).rtt,null)
 sampler.sample(report(1000,10000,100))
 const reset=sampler.sample(report(2000,100,1))
 assert.equal(reset.download,null)
 assert.equal(reset.totalBytes,10100)
})
test('selected ICE RTT is seconds converted to ms and transport bytes not double counted', () => {
 const sampler=new VoiceStatsSampler()
 const rows=report(1000,1000,10)
 rows[0].rows.push({id:'ice',type:'candidate-pair',timestamp:1000,state:'succeeded',nominated:true,currentRoundTripTime:.123,bytesReceived:90000})
 const sample=sampler.sample(rows)
 assert.equal(sample.rtt,123)
 assert.equal(sample.totalBytes,1000)
})
