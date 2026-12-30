interface Illustration { color: string; photo: string; letter: string; svg: string }
export function portrait(name: string, me: boolean, stored: string): Illustration;
interface Due { text: string; said: string }
export function formatDue(due: string, lang: string, shortDate: (iso: string) => string): Due;
