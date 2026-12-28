require "set"

module Shop
  LIMIT = 10

  class Order < Base
    attr_reader :price, :count
    RATE = 2

    def initialize(price, count = 1, *rest, key: 3, &block)
      @price = price
      @count = count
    end

    def self.build(price)
      new(price)
    end

    def total
      sum = @price * LIMIT
      [1].each { |item; extra| sum += item }
      begin
        helper(sum)
      rescue ArgumentError => err
        raise err
      end
      "total #{sum}"
    end

    alias amount total
  end
end

Shop::Order.build(1).total
