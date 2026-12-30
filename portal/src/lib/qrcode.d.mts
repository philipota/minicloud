export declare function qrcode(typeNumber: number, errorCorrectionLevel: string): {
  addData(data: string, mode?: string): void;
  make(): void;
  getModuleCount(): number;
  createSvgTag(opts?: { cellSize?: number; margin?: number; scalable?: boolean }): string;
};
export default qrcode;
