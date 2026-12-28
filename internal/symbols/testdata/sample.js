import React, { useState as state } from "react";
import * as api from "./api";

const LIMIT = 10;
let { first, second: renamed } = api;

export class Cart extends React.Component {
  static size = 3;
  #secret = 1;
  constructor(items) {
    super();
    this.items = items;
  }
  total(rate = 1) {
    const sum = this.items.length * rate;
    return sum + this.#secret;
  }
}

export function build(name, ...rest) {
  let cart = new Cart(rest);
  const inner = (x) => x + LIMIT;
  function helper(y) { return inner(y); }
  try { cart.total(helper(2)); } catch (err) { throw err; }
  for (const item of rest) { cart.items.push(item); }
  return `build ${name}`;
}

const render = (props) => <Panel title={props.title}><b>render</b></Panel>;

const tools = {
  open() { return build("x"); },
  close: () => null,
  LIMIT,
};

function* walk() {}
Cart.prototype.extra = function () {};
module.exports.helper2 = function (z) { return z; };
