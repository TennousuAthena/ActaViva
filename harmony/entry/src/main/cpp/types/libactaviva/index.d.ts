declare const library: {
  invoke(method: string, params: string, destination?: number): Promise<string>;
  start(method: string, params: string, listener: (kind: number, data: string) => void): number;
  cancel(id: number): void;
};
export default library;
