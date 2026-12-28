use std::collections::HashMap as Map;

const LIMIT: u32 = 10;
static NAME: &str = "Order";

#[derive(Debug)]
pub struct Order<T> {
    price: u32,
    item: T,
}

pub enum Color { Red, Custom { code: u8 }, Pair(u8) }

pub trait Priced {
    type Unit;
    fn total(&self, rate: u32) -> u32;
}

type Alias = Map<String, u32>;

impl<T> Priced for Order<T> {
    type Unit = u32;
    fn total(&self, rate: u32) -> u32 {
        let sum = self.price * rate + LIMIT;
        let (left, right) = (1, 2);
        let op = |x| x + sum;
        for i in 0..3 { op(i); }
        if let Some(inner) = find(left) { return inner; }
        match sum { n if n > right => n, _ => helper(sum) }
    }
}

macro_rules! square { ($x:expr) => { $x * $x }; }

mod util { pub fn helper(v: u32) -> u32 { square!(v) } }

union Raw { bits: u32 }
