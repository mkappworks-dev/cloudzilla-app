import { Base, type Shape } from "./base";

export interface Item<T> extends Shape {
  id: number;
  label?: string;
  rename(next: string): void;
}

export type Pair = [Item<string>, Item<number>];

export enum Color { Red, Green = 2 }

namespace Util {
  export function pad(s: string): string { return s; }
}

export abstract class Repo<T> extends Base implements Item<T> {
  private readonly cache: Map<string, T> = new Map();
  constructor(public id: number, name: string) { super(name); }
  abstract load(key: string): T;
  get size(): number { return this.cache.size; }
  find(key: string): T | undefined {
    const hit = this.cache.get(key);
    return hit;
  }
}

declare function external(a: number): void;
export const color: Color = Color.Red;
function over(a: string): void;
function over(a: any) { external(a as number); Util.pad(a); }
