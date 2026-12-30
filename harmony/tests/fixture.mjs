// Loopback only. This server handles the test PCM clip and canned replies.
// It is never linked into an app. No device receives the host's oMLX key.
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

const sample = readFileSync(process.env.ACTAVIVA_TEST_PCM)
const modelsDir = process.env.ACTAVIVA_TEST_MODELS || ''
const useOMLX = process.argv.includes('--omlx')
const model = 'Qwen3-ASR-1.7B-8bit'
let packMode = 'normal'
const chinese = {
  title: 'Library', kind: 'meeting', summary: '图书馆下周一上午九点开放，嘉慧负责发送通知。',
  topics: [{ title: '开放安排', summary: '周一上午开放。', evidence: ['L1'] }],
  todos: [{ text: '发送通知', owner: '嘉慧', evidence: ['L1'] }]
}
const english = {
  title: 'Library', kind: 'meeting', summary: 'The library opens at nine on Monday. A notice will go out.',
  topics: [{ title: 'Opening', summary: 'Monday morning', evidence: ['L1'] }],
  todos: [{ text: 'Send a notice', owner: 'Jia', evidence: ['L1'] }]
}
const denied = () => new Response(null, { status: 400 })
Bun.serve({
  hostname: '127.0.0.1', port: 31683, idleTimeout: 120, maxRequestBodySize: 1024 * 1024,
  async fetch(req) {
    const path = new URL(req.url).pathname
    if (req.method === 'GET' && path === '/v1/models') return Response.json({ data: [{ id: 'fixture-chat' }, { id: 'whisper-fixture' }] })
    if (req.method === 'GET' && path === '/test/packs-ready') return Response.json({ ready: !!modelsDir })
    if (req.method !== 'POST') return denied()
    if (path === '/test/packs-mode') {
      const body = await req.json()
      if (['normal', 'corrupt', 'slow', 'offline'].includes(body.mode)) {
        packMode = body.mode
        return Response.json({ mode: packMode })
      }
      return denied()
    }
    if (path === '/empty/v1/audio/transcriptions') return Response.json({ text: '' })
    if (path === '/v1/audio/transcriptions') {
      const form = await req.formData()
      const audio = form.get('file')
      if (!(audio instanceof File) || form.get('model') !== model || form.get('language') !== 'zh') return denied()
      const bytes = Buffer.from(await audio.arrayBuffer())
      if (bytes.length < 12044 || !sample.includes(bytes.subarray(44))) return denied()
      if (!useOMLX) {
        const text = '图书馆下周一上午九点开放。嘉慧负责发送通知。'
        return Response.json({ text, segments: [{ start: 0, end: Math.round((bytes.length - 44) / 3200) / 10, text }] })
      }
      const body = new FormData()
      body.set('file', audio, 'sample.wav')
      body.set('model', model)
      body.set('response_format', 'json')
      const key = process.env.OMLX_API_KEY
      const res = await fetch('http://127.0.0.1:8000/v1/audio/transcriptions', {
        method: 'POST', body, redirect: 'error', headers: key ? { Authorization: 'Bearer ' + key } : {}
      })
      if (!res.ok) return denied()
      return Response.json({ text: (await res.json()).text })
    }
    if (path === '/v1/chat/completions') {
      const request = await req.json()
      if (request.model !== 'fixture') return denied()
      const question = request.messages.at(-1).content
      if (request.messages.some(m => m.role === 'system' && m.content.includes('live mind map'))) {
        if (!question.includes('[0]')) return denied()
        const content = JSON.stringify({topics:[{title:'Library', points:[{index:0, text:'Opening hours'}]}]})
        return Response.json({ choices: [{ message: { role:'assistant', content }, finish_reason:'stop' }] })
      }
      if (question.startsWith('Write the notes')) {
        const prompt = request.messages.filter(m => m.role === 'system').map(m => m.content).join('\n')
        if (prompt.includes('is the person who keeps these notes') || !prompt.includes('use third person')) return denied()
      }
      const prompt = request.messages.find(m => m.role === 'system')?.content || ''
      // Imported audio can sort ahead of the synthetic transcript when the
      // test crosses a second boundary. Cite the actual library line.
      const opening = prompt.match(/\[(R\d+) L1 [^\]]*\] [^\n]*图书馆/)?.[1]
      const content = question.startsWith('The user is looking for:')
        ? JSON.stringify({ recordings: ['R1', 'R2', 'R3'].map(id => ({ id, why: 'Library' })), keywords: ['图书馆'] })
        : prompt.includes('questions from their own recordings') && opening ? '09:00 [' + opening + ' L1]'
        : prompt.includes('think with one of their recordings') ? 'Opening [L1]'
        : question.includes('When?') ? '09:00 [L1]' : JSON.stringify(question.includes('English') ? english : chinese)
      return Response.json({ choices: [{ message: { role: 'assistant', content }, finish_reason: 'stop' }] })
    }
    return denied()
  }
})

if (modelsDir) {
  Bun.serve({
    hostname: '127.0.0.1', port: 18443, idleTimeout: 120,
    async fetch(req) {
      const path = new URL(req.url).pathname
      if (req.method !== 'GET' || !path.startsWith('/packs/')) return denied()
      const name = path.slice('/packs/'.length)
      if (!name || name.includes('/') || name.includes('..')) return denied()
      if (packMode === 'offline') return new Response(null, { status: 503 })
      const full = join(modelsDir, name)
      if (!existsSync(full)) return new Response(null, { status: 404 })
      const data = readFileSync(full)
      if (packMode === 'corrupt' && name.endsWith('.tzf.gz')) {
        const bad = Buffer.from(data)
        bad[bad.length - 1] ^= 0xff
        return new Response(bad, { headers: { 'Content-Type': 'application/octet-stream' } })
      }
      if (packMode === 'slow') {
        let pos = 0
        const chunk = 65536
        const stream = new ReadableStream({
          async pull(controller) {
            if (pos >= data.length) { controller.close(); return }
            controller.enqueue(data.subarray(pos, Math.min(data.length, pos + chunk)))
            pos += chunk
            await Bun.sleep(120)
          }
        })
        return new Response(stream, { headers: { 'Content-Type': 'application/octet-stream' } })
      }
      return new Response(data, { headers: { 'Content-Type': 'application/octet-stream' } })
    }
  })
}
console.log('ActaViva test service on 127.0.0.1:31683. Transcription: ' + (useOMLX ? 'oMLX' : 'fixture') + (modelsDir ? ' + TinyASR packs on 18443' : ''))
