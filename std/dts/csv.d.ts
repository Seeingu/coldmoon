export interface CSVParseOptions {
  delimiter?: string;
  comment?: string;
  trimLeadingSpace?: boolean;
  headers?: string[];
}

export interface CSVStringifyOptions {
  delimiter?: string;
  crlf?: boolean;
  headers?: string[];
}

export declare function parse(text: string, options?: CSVParseOptions): string[][];
export declare function parseRecords(text: string, options?: CSVParseOptions): Record<string, string>[];
export declare function stringify(rows: string[][], options?: CSVStringifyOptions): string;
export declare function stringifyRecords(records: Record<string, unknown>[], options?: CSVStringifyOptions): string;
