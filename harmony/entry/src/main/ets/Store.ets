import library from 'libactaviva.so'
import { language } from './Theme'

export interface Line { idx: number; start: number; end: number; speaker: number; text: string }
export interface Item { id: string; title: string; date: string; duration: number; folder: string; summary: string }
export interface Folder { path: string; name: string; parent: string; count: number }
export interface Todo { evidence: number[]; id: number; rec_id: string; status: string; title: string; text: string; owner: string; due: string }
export interface Topic { title: string; summary: string; start: number }
export interface Point { text: string; t?: number }
interface Notes { summary: string; topics: Topic[]; conclusions: Point[]; todos: Point[]; questions: Point[] }
export interface Reference { text: string; t: number }
export interface Answer { answer: string; refs: Record<string, Reference> }
export interface Detail {
  item: Item
  audio: string
  lines: Line[]
  notes?: Notes
  undo: boolean
  speakers: Record<string, string>
}
interface Reach { where: string; host: string; plain: boolean }
export interface Model { url: string; model: string; key?: string; saved?: boolean; clear?: boolean; reach?: Reach }
export interface Models { asr: Model; llm: Model; disableSystem?: boolean }
export interface Shelf { records: Item[]; folders: Folder[]; todos: Todo[]; pending: string[]; config: Models }
interface Payload {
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
}
interface Reply<T> { error?: string; data: T }

export class Store {
  home: string = ''
  async call<T>(method: string, payload: Payload = {}): Promise<T> {
    payload.locale = language()
    payload.utcOffset = -new Date().getTimezoneOffset()
    payload.home = this.home
    const raw = await library.invoke(method, JSON.stringify(payload))
    const reply: Reply<T> = JSON.parse(raw) as Reply<T>
    if (reply.error) { throw new Error(reply.error) }
    return reply.data
  }
}

export function clock(seconds: number): string {
  const n = Math.max(0, Math.floor(seconds))
  return (n >= 3600 ? Math.floor(n / 3600).toString() + ':' : '') + Math.floor(n / 60 % 60).toString().padStart(2, '0') + ':' + (n % 60).toString().padStart(2, '0')
}
