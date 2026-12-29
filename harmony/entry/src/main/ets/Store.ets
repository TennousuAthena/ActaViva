import library from 'libactaviva.so'
import { language } from './Theme'

export interface LiveLine { index: number; start: number; end: number; text: string; speaker: number; name: string }
export interface LivePoint { index: number; start: number; text: string }
export interface Branch { title: string; points: LivePoint[] }
export interface Voice { vector: number[]; count: number; name: string }
export interface Analysis { voices: Voice[]; name: string; speaker: number; topics: Branch[] }
export interface EditPart { speaker: number; name: string; text: string }
export interface Line { idx: number; start: number; end: number; speaker: number; text: string }
export interface Kind { id: string; name: string; count: number; built_in: boolean; base: string; hint: string }
export interface Tag { name: string; count: number }
export interface Word { word: string; heard: string[]; note: string; fixes: number }
export interface Taxonomy { kinds: Kind[]; tags: Tag[]; words: Word[]; autofix: boolean; affected: number }
export interface Item { kind: string; tags: string[]; audio: boolean; id: string; title: string; date: string; duration: number; folder: string; summary: string }
export interface Folder { path: string; name: string; parent: string; count: number }
export interface Todo { evidence: number[]; id: number; rec_id: string; status: string; title: string; text: string; owner: string; due: string }
export interface Topic { title: string; summary: string; start: number }
export interface Point { text: string; t?: number }
interface Notes { summary: string; topics: Topic[]; conclusions: Point[]; todos: Point[]; questions: Point[] }
export interface Reference { rec_id?: string; title?: string; text?: string; t?: number }
export interface Turn { role: string; text: string }
export interface Answer { answer: string; refs: Record<string, Reference> }
export interface Insight { id: number; kind: string; content: string; model: string; refs: Record<string, Reference> }
export interface Detail {
  insights: Insight[]
  item: Item
  audio: string
  lines: Line[]
  notes?: Notes
  topics?: Branch[]
  undo: boolean
  speakers: Record<string, string>
}
export interface Reach { where: string; host: string; plain: boolean }
export interface ModelPrivacy { local: boolean; text: string; warning?: string }
export interface Model {
  privacy?: ModelPrivacy
  consent?: string; id?: string; provider?: string; maker?: string; name?: string; title?: string; choices?: string[]; destinations?: string; api?: string
  url: string; model: string; key?: string; saved?: boolean; clear?: boolean; reach?: Reach }
export interface Models {
  privacy?: ModelPrivacy
  owner?: string; aliases?: string[]; ask?: Model; insight?: Model; services?: Model[]; presets?: Model[]; uses?: Record<string, string>; backup?: boolean
  asrPresets?: Model[]; asr: Model; llm: Model; liveModel?: string; disableSystem?: boolean }
export interface Shelf { kinds?: Kind[]; tags?: Tag[]; records: Item[]; folders: Folder[]; todos: Todo[]; pending: string[]; config: Models }
export interface Payload {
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
  async call<T>(method: string, payload: Payload = {}, destination?: number): Promise<T> {
    payload.locale = language()
    payload.utcOffset = -new Date().getTimezoneOffset()
    payload.home = this.home
    const raw = await library.invoke(method, JSON.stringify(payload), destination)
    const reply: Reply<T> = JSON.parse(raw) as Reply<T>
    if (reply.error) { throw new Error(reply.error) }
    return reply.data
  }
}

export function clock(seconds: number): string {
  const n = Math.max(0, Math.floor(seconds))
  return (n >= 3600 ? Math.floor(n / 3600).toString() + ':' : '') + Math.floor(n / 60 % 60).toString().padStart(2, '0') + ':' + (n % 60).toString().padStart(2, '0')
}
