import library from 'libactaviva.so'
import { language } from './Theme'

export interface LiveLine { index: number; start: number; end: number; text: string; speaker: number; name: string }
export interface LivePoint { kind?: string; label?: string; through?: number; index: number; start: number; text: string }
export interface Branch { title: string; points: LivePoint[] }
export interface Voice { vector: number[]; count: number; name: string }
export interface Analysis { voices: Voice[]; name: string; speaker: number; topics: Branch[] }
export interface EditPart { speaker: number; name: string; text: string }
export interface Line { idx: number; start: number; end: number; speaker: number; text: string }
export interface Kind { icon?: string; color?: string; id: string; name: string; count: number; built_in: boolean; base: string; hint: string }
export interface Tag { color?: string; name: string; count: number }
export interface Word { word: string; heard: string[]; note: string; fixes: number }
export interface Taxonomy { removed?: Word; corrections?: number[]; kinds: Kind[]; tags: Tag[]; words: Word[]; autofix: boolean; affected: number }
export interface Hit { spans?: number[][]; who?: string; text: string; start: number; idx: number }
export interface Match { total?: number; note_total?: number; lines: Hit[]; notes?: Point[]; why?: string }
export interface Recalled extends Match { id: string; title: string }
export interface Results { recordings: Recalled[] }
export interface FolderGone { paths: string[]; recordings: Record<string, string> }
export interface Item { pcm: boolean; silent_sample: boolean; minutes: string; people: string[]; open: number; hit?: Match; kind: string; tags: string[]; audio: boolean; id: string; title: string; date: string; duration: number; folder: string; summary: string }
export interface Folder { path: string; name: string; parent: string; count: number }
export interface Todo { owners?: string[]; t?: number; recorded_at?: string; evidence: number[]; id: number; rec_id: string; status: string; title: string; text: string; owner: string; due: string }
export interface Cause { label: string; detail: string; t?: number }
export interface Fishbone { question: string; branches: Cause[] }
export interface Term { name: string; heard: string[]; note: string }
export interface Topic { points: Point[]; fishbone?: Fishbone; title: string; summary: string; start: number }
export interface Point { spans?: number[][]; field?: string; text: string; t?: number }
interface Notes { polished: string; terms: Term[]; summary: string; topics: Topic[]; conclusions: Point[]; todos: Point[]; questions: Point[] }
export interface Reference { rec_id?: string; title?: string; text?: string; t?: number }
export interface Turn { role: string; text: string }
export interface Answer { answer: string; refs: Record<string, Reference> }
export interface Insight { created_at: string; id: number; kind: string; content: string; model: string; refs: Record<string, Reference> }
export interface Detail {
  todos: Todo[]
  conclusions: string
  questions: string
  insights: Insight[]
  item: Item
  audio: string
  lines: Line[]
  notes?: Notes
  topics?: Branch[]
  stale: boolean
  undo: boolean
  speakers: Record<string, string>
}
export interface Reach { where: string; host: string; plain: boolean }
export interface ModelPrivacy { local: boolean; text: string; warning?: string }
export interface Model {
  effort?: string
  privacy?: ModelPrivacy
  consent?: string; id?: string; provider?: string; maker?: string; name?: string; title?: string; choices?: string[]; destinations?: string; api?: string
  url: string; model: string; key?: string; saved?: boolean; clear?: boolean; reach?: Reach }
export interface RecognitionLanguage { id: string; name: string }
export interface LanguageSupport { supported: boolean; auto_only?: boolean; note?: string }
export interface Models {
  language?: string; languages?: RecognitionLanguage[]; languageSupport?: LanguageSupport
  liveNotesModel?: string
  privacy?: ModelPrivacy
  owner?: string; aliases?: string[]; ask?: Model; insight?: Model; services?: Model[]; presets?: Model[]; uses?: Record<string, string>; backup?: boolean
  asrPresets?: Model[]; asr: Model; llm: Model; liveModel?: string; disableSystem?: boolean }
export interface Portrait { name: string; avatar: string; me: boolean }
export interface Silence { after: number; countdown: number; level: number }
export interface Shelf { people?: Portrait[]; silence?: Silence; mine?: number; kinds?: Kind[]; tags?: Tag[]; records: Item[]; folders: Folder[]; todos: Todo[]; pending: string[]; config: Models }
export interface Payload {
  moveHeard?: Record<string, string[]>
  gone?: FolderGone
  word?: Word
  corrections?: number[]
  utcOffset?: number
  home?: string
  locale?: string
  id?: string
  value?: string
  was?: string
  index?: number
  folder?: string
  mic?: boolean
  system?: boolean
  canFallback?: boolean
  disableSystem?: boolean
  asr?: Model
  llm?: Model
  lines?: Line[]
  parts?: EditPart[]
  history?: Turn[]
  turns?: LiveLine[]
  voices?: Voice[]
  topics?: Branch[]
  model?: string
  values?: string[]
  enabled?: boolean
}
interface Reply<T> { error?: string; data: T }

export class Store {
  home: string = ''
  private pending: Map<Promise<string>, string> = new Map()
  liveNotesModel: string = ''
  async waitForNotes(model: string): Promise<void> {
    // The bridge starts a fresh Go process per request, so the notes in
    // flight are tracked here, by the recipient chosen by core.
    for (const request of Array.from(this.pending.keys())) {
      if (this.pending.get(request) === model) { await request.catch(() => '') }
    }
  }
  async call<T>(method: string, payload: Payload = {}, destination?: number): Promise<T> {
    payload.locale = language()
    payload.utcOffset = -new Date().getTimezoneOffset()
    payload.home = this.home
    const request = library.invoke(method, JSON.stringify(payload), destination)
    if (method === 'notes' && this.liveNotesModel) { this.pending.set(request, this.liveNotesModel) }
    let raw = ''
    try { raw = await request } finally { this.pending.delete(request) }
    const reply: Reply<T> = JSON.parse(raw) as Reply<T>
    if (reply.error) { throw new Error(reply.error) }
    return reply.data
  }
}

export function clock(seconds: number): string {
  const n = Math.max(0, Math.floor(seconds))
  return (n >= 3600 ? Math.floor(n / 3600).toString() + ':' : '') + Math.floor(n / 60 % 60).toString().padStart(2, '0') + ':' + (n % 60).toString().padStart(2, '0')
}

export function displayDate(value: string, month: boolean = false, dateOnly: boolean = false): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) { return value }
  const options: Intl.DateTimeFormatOptions = { month: month ? 'long' : 'short' }
  if (month || date.getFullYear() !== new Date().getFullYear()) { options.year = 'numeric' }
  if (!month) { options.day = 'numeric' }
  if (!month && !dateOnly) { options.hour = '2-digit'; options.minute = '2-digit' }
  return date.toLocaleString(language(), options)
}
