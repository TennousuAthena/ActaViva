declare const library: {
  open(options: string, listener: (kind: number, id: number, data: string) => void): Promise<void>;
  close(): Promise<void>;
  call(id: number, method: string, args: string): void;
  cancel(id: number): void;
  answer(id: number, data: string): void;
  advance(id: number, done: number): void;
};
export default library;
