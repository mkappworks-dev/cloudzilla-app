package symbols

import (
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	// One package per grammar: the library's `grammars` package links every grammar it has, GPL ones included.
	"github.com/odvcencio/gotreesitter/grammars/c_sharp"
	"github.com/odvcencio/gotreesitter/grammars/java"
	"github.com/odvcencio/gotreesitter/grammars/php"
	"github.com/odvcencio/gotreesitter/grammars/python"
	"github.com/odvcencio/gotreesitter/grammars/ruby"
	"github.com/odvcencio/gotreesitter/grammars/rust"
	"github.com/odvcencio/gotreesitter/grammars/templ"
)

func golangGrammar(load func() *ts.Language) *grammar {
	return &grammar{
		family: "go",
		pool:   pool(load),
		names: byName(map[string]leafKind{
			"identifier package_identifier": plainName,
			"field_identifier":              memberName,
			"type_identifier":               typeName,
		}),
		scopes: byName(map[string]scopeKind{
			"function_declaration method_declaration func_literal function_type method_elem": funcScope,
			"type_spec type_alias": classScope,
			"block if_statement for_statement expression_switch_statement type_switch_statement expression_case type_case default_case communication_case": blockScope,
		}),
		defs: defs(
			definition{Function, 0, "function_declaration.name"},
			definition{Method, 0, "method_declaration.name method_elem.name"},
			definition{Type, goType, "type_spec.name type_alias.name"},
			definition{Field, 0, "field_declaration.name"},
			definition{Constant, 0, "const_spec.name"},
			definition{Variable, 0, "var_spec.name type_switch_statement.alias"},
			definition{Variable, once, "short_var_declaration.left range_clause.left receive_statement.left"},
			definition{Parameter, 0, "parameter_declaration.name variadic_parameter_declaration.name"},
			definition{TypeParam, 0, "type_parameter_declaration.name"},
			definition{Alias, 0, "import_spec.name"},
		),
		via:     byEdge(map[string]part{"expression_list.": plainPart}),
		members: edges("selector_expression.field qualified_type.name"),
		// `Order{Price: 1}` names a field; a map's key looks the same, and fields are far more common.
		memberOf: map[edge]edge{toEdge("literal_element."): toEdge("keyed_element.key")},
		calls:    edges("call_expression.function"),
		builtins: set("any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr"),
	}
}

func templGrammar() *grammar {
	g := golangGrammar(templ.Language)
	g.names["component_identifier"] = plainName
	g.names["css_identifier"] = plainName
	g.names["script_identifier"] = plainName
	g.scopes["component_declaration"] = funcScope
	g.scopes["css_declaration"] = funcScope
	g.scopes["script_declaration"] = funcScope
	g.scopes["component_block"] = blockScope
	g.scopes["component_if_statement"] = blockScope
	g.scopes["component_for_statement"] = blockScope
	for _, parent := range []string{"component_declaration", "css_declaration", "script_declaration"} {
		g.defs[edge{parent, "name"}] = rule{kind: Function}
	}
	g.calls[toEdge("component_import.name")] = true
	return g
}

func scriptGrammar(load func() *ts.Language) *grammar {
	return &grammar{
		family: "javascript",
		pool:   pool(load),
		names: byName(map[string]leafKind{
			"identifier shorthand_property_identifier shorthand_property_identifier_pattern": plainName,
			"property_identifier private_property_identifier":                                memberName,
			"type_identifier": typeName,
		}),
		scopes: byName(map[string]scopeKind{
			"function_declaration generator_function_declaration function_expression generator_function arrow_function method_definition":     funcScope,
			"function_type constructor_type function_signature method_signature abstract_method_signature call_signature construct_signature": funcScope,
			"class_declaration class abstract_class_declaration interface_declaration type_alias_declaration enum_declaration":                classScope,
			"statement_block for_statement for_in_statement catch_clause switch_body":                                                         blockScope,
			"internal_module module": openScope,
		}),
		defs: defs(
			definition{Function, 0, "function_declaration.name generator_function_declaration.name"},
			definition{Class, 0, "class_declaration.name abstract_class_declaration.name"},
			definition{Method, 0, "method_definition.name method_signature.name abstract_method_signature.name"},
			definition{Method, onlyFunction, "pair.key"},
			definition{Field, 0, "field_definition.property public_field_definition.name property_signature.name"},
			definition{Variable, maybeFunction, "variable_declarator.name"},
			definition{Variable, 0, "for_in_statement.left catch_clause.parameter"},
			definition{Parameter, 0, "formal_parameters. arrow_function.parameter required_parameter.pattern optional_parameter.pattern"},
			definition{Alias, 0, "import_specifier.alias namespace_import."},
			definition{Interface, 0, "interface_declaration.name"},
			definition{Type, 0, "type_alias_declaration.name"},
			definition{Enum, 0, "enum_declaration.name"},
			definition{Constant, 0, "enum_body.name enum_assignment.name"},
			definition{Module, 0, "internal_module.name module.name"},
			definition{Declaration, 0, "function_signature.name"},
			definition{TypeParam, 0, "type_parameter.name"},
		),
		via: byEdge(map[string]part{
			"object_pattern. array_pattern. rest_pattern. pair_pattern.value assignment_pattern.left object_assignment_pattern.left": plainPart,
		}),
		members:   edges("member_expression.property nested_type_identifier.name"),
		calls:     edges("call_expression.function jsx_opening_element.name jsx_closing_element.name jsx_self_closing_element.name"),
		types:     edges("new_expression.constructor extends_clause.value class_heritage."),
		hoists:    set("variable_declaration"),
		functions: set("arrow_function function_expression generator_function"),
		rename: func(w *walker, o *occurrence) bool {
			// <div> is an element of the page, <Panel> a name in the code.
			return !strings.HasPrefix(w.up(1).typ, "jsx_") || w.up(0).typ != "identifier" || startsUpper(o.text)
		},
		extra: func(w *walker, o *occurrence) rule {
			if w.edgeAt(0) != toEdge("member_expression.property") || w.edgeAt(1) != toEdge("assignment_expression.left") {
				return rule{}
			}
			if object := w.up(1).node.ChildByFieldName("object", w.lang); object != nil && object.Type(w.lang) == "this" {
				return rule{Field, once}
			}
			if w.isFunction(w.up(2).node) {
				return rule{kind: Method}
			}
			return rule{}
		},
	}
}

func pythonGrammar() *grammar {
	return &grammar{
		family: "python",
		pool:   pool(python.Language),
		names:  map[string]leafKind{"identifier": plainName},
		scopes: byName(map[string]scopeKind{
			"function_definition lambda list_comprehension set_comprehension dictionary_comprehension generator_expression": funcScope,
			"class_definition": classScope,
		}),
		defs: defs(
			definition{Function, 0, "function_definition.name"},
			definition{Class, 0, "class_definition.name"},
			definition{Variable, once, "assignment.left named_expression.name for_statement.left as_pattern_target."},
			definition{Variable, 0, "for_in_clause.left"},
			definition{Parameter, 0, "parameters. lambda_parameters. default_parameter.name typed_default_parameter.name"},
			definition{Alias, 0, "aliased_import.alias"},
		),
		via: byEdge(map[string]part{
			"pattern_list. tuple_pattern. list_pattern. list_splat_pattern. dictionary_splat_pattern. typed_parameter.": plainPart,
		}),
		members: edges("attribute.attribute keyword_argument.name"),
		calls:   edges("call.function decorator."),
		types:   edges("type."),
		outer:   set("global_statement nonlocal_statement"),
		extra: func(w *walker, o *occurrence) rule {
			switch w.edgeAt(0) {
			case toEdge("type."):
				if w.edgeAt(1) == toEdge("type_alias_statement.left") {
					return rule{kind: Type}
				}
			case toEdge("attribute.attribute"):
				if e := w.edgeAt(1); e != toEdge("assignment.left") && (e != toEdge("pattern_list.") || w.edgeAt(2) != toEdge("assignment.left")) {
					return rule{}
				}
				if object := w.up(1).node.ChildByFieldName("object", w.lang); object != nil {
					if self := object.Text(w.src); self == "self" || self == "cls" {
						return rule{Field, once}
					}
				}
			}
			return rule{}
		},
	}
}

func javaGrammar() *grammar {
	return &grammar{
		family: "java",
		pool:   pool(java.Language),
		names:  map[string]leafKind{"identifier": plainName, "type_identifier": typeName},
		scopes: byName(map[string]scopeKind{
			"method_declaration constructor_declaration compact_constructor_declaration lambda_expression static_initializer":               funcScope,
			"class_declaration interface_declaration enum_declaration record_declaration annotation_type_declaration class_body":            classScope,
			"block for_statement enhanced_for_statement catch_clause try_with_resources_statement switch_block_statement_group switch_rule": blockScope,
		}),
		defs: defs(
			definition{Class, 0, "class_declaration.name record_declaration.name"},
			definition{Interface, 0, "interface_declaration.name annotation_type_declaration.name"},
			definition{Enum, 0, "enum_declaration.name"},
			definition{Method, 0, "method_declaration.name constructor_declaration.name compact_constructor_declaration.name annotation_type_element_declaration.name"},
			definition{Constant, 0, "enum_constant.name"},
			definition{Variable, 0, "variable_declarator.name catch_formal_parameter.name resource.name enhanced_for_statement.name instanceof_expression.name type_pattern. record_pattern_component."},
			definition{Parameter, component, "formal_parameter.name"},
			definition{Parameter, 0, "lambda_expression.parameters inferred_parameters."},
			definition{TypeParam, 0, "type_parameter."},
		),
		members: edges("field_access.field method_invocation.name element_value_pair.key"),
		calls:   edges("method_invocation.name"),
		types:   edges("marker_annotation.name annotation.name"),
	}
}

func csharpGrammar() *grammar {
	return &grammar{
		family: "csharp",
		pool:   pool(c_sharp.Language),
		names:  map[string]leafKind{"identifier": plainName, "implicit_parameter": plainName},
		scopes: byName(map[string]scopeKind{
			"method_declaration constructor_declaration destructor_declaration operator_declaration conversion_operator_declaration":               funcScope,
			"local_function_statement lambda_expression anonymous_method_expression accessor_declaration delegate_declaration indexer_declaration": funcScope,
			"class_declaration struct_declaration interface_declaration record_declaration enum_declaration":                                       classScope,
			"block for_statement foreach_statement catch_clause using_statement switch_section switch_expression_arm":                              blockScope,
		}),
		defs: defs(
			definition{Class, 0, "class_declaration.name record_declaration.name"},
			definition{Struct, 0, "struct_declaration.name"},
			definition{Interface, 0, "interface_declaration.name"},
			definition{Enum, 0, "enum_declaration.name"},
			definition{Type, 0, "delegate_declaration.name"},
			definition{Method, 0, "method_declaration.name constructor_declaration.name"},
			definition{Function, 0, "local_function_statement.name"},
			definition{Field, 0, "property_declaration.name event_declaration.name"},
			definition{Constant, 0, "enum_member_declaration.name"},
			definition{Variable, 0, "variable_declarator.name foreach_statement.left catch_declaration.name declaration_pattern.name recursive_pattern.name declaration_expression.name"},
			definition{Parameter, component, "parameter.name"},
			definition{Parameter, 0, "lambda_expression.parameters"},
			definition{TypeParam, 0, "type_parameter.name"},
			definition{Alias, 0, "using_directive.name"},
		),
		via:      byEdge(map[string]part{"parenthesized_variable_designation.name": plainPart}),
		members:  edges("member_access_expression.name member_binding_expression.name qualified_name.name"),
		memberOf: map[edge]edge{toEdge("generic_name."): toEdge("member_access_expression.name")},
		calls:    edges("invocation_expression.function"),
		types:    edges("base_list. method_declaration.returns attribute.name"),
	}
}

func cGrammar(load func() *ts.Language) *grammar {
	return &grammar{
		family: "c",
		pool:   pool(load),
		names: byName(map[string]leafKind{
			"identifier namespace_identifier": plainName,
			"field_identifier":                memberName,
			"type_identifier":                 typeName,
		}),
		scopes: byName(map[string]scopeKind{
			"function_definition lambda_expression preproc_function_def":                funcScope,
			"struct_specifier class_specifier union_specifier enum_specifier":           classScope,
			"compound_statement for_statement for_range_loop catch_clause if_statement": blockScope,
			"template_declaration": genericScope,
		}),
		defs: defs(
			definition{Function, 0, "function_definition.declarator"},
			definition{Variable, 0, "declaration.declarator for_range_loop.declarator"},
			definition{Field, 0, "field_declaration.declarator"},
			definition{Parameter, 0, "parameter_declaration.declarator optional_parameter_declaration.declarator variadic_parameter_declaration.declarator preproc_params."},
			definition{Type, 0, "type_definition.declarator alias_declaration.name concept_definition.name"},
			definition{Struct, hasBody, "struct_specifier.name union_specifier.name"},
			definition{Class, hasBody, "class_specifier.name"},
			definition{Enum, hasBody, "enum_specifier.name"},
			definition{Constant, 0, "enumerator.name"},
			definition{Macro, 0, "preproc_def.name preproc_function_def.name"},
			definition{TypeParam, 0, "type_parameter_declaration. optional_type_parameter_declaration.name"},
		),
		via: byEdge(map[string]part{
			"pointer_declarator.declarator array_declarator.declarator init_declarator.declarator reference_declarator. structured_binding_declarator. variadic_declarator. attributed_declarator.": plainPart,
			"function_declarator.declarator": functionPart,
			"parenthesized_declarator.":      groupPart,
			"qualified_identifier.name":      qualifiedPart,
		}),
		members: edges("field_expression.field qualified_identifier.name"),
		calls:   edges("call_expression.function"),
	}
}

func rustGrammar() *grammar {
	return &grammar{
		family: "rust",
		pool:   pool(rust.Language),
		names: byName(map[string]leafKind{
			"identifier shorthand_field_identifier": plainName,
			"field_identifier":                      memberName,
			"type_identifier":                       typeName,
		}),
		scopes: byName(map[string]scopeKind{
			"function_item function_signature_item closure_expression":        funcScope,
			"struct_item enum_item union_item trait_item impl_item type_item": classScope,
			"block for_expression if_expression while_expression match_arm":   blockScope,
		}),
		defs: defs(
			definition{Function, 0, "function_item.name function_signature_item.name"},
			definition{Struct, 0, "struct_item.name union_item.name"},
			definition{Enum, 0, "enum_item.name"},
			definition{Trait, 0, "trait_item.name"},
			definition{Type, 0, "type_item.name associated_type.name"},
			definition{Constant, 0, "const_item.name enum_variant.name"},
			definition{Variable, 0, "static_item.name"},
			definition{Macro, 0, "macro_definition.name"},
			definition{Module, 0, "mod_item.name"},
			definition{Field, 0, "field_declaration.name"},
			definition{Parameter, 0, "parameter.pattern closure_parameters."},
			definition{Variable, lowerCase, "let_declaration.pattern for_expression.pattern let_condition.pattern match_pattern."},
			definition{TypeParam, 0, "type_parameter.name const_parameter.name"},
			definition{Alias, 0, "use_as_clause.alias"},
		),
		via: byEdge(map[string]part{
			"tuple_pattern. tuple_struct_pattern. slice_pattern. ref_pattern. mut_pattern. reference_pattern. captured_pattern. or_pattern. field_pattern.name field_pattern.pattern struct_pattern.": plainPart,
		}),
		members: edges("scoped_identifier.name scoped_type_identifier.name"),
		calls:   edges("call_expression.function macro_invocation.macro"),
		ignore:  edges("lifetime."),
	}
}

func rubyGrammar() *grammar {
	return &grammar{
		family: "ruby",
		pool:   pool(ruby.Language),
		names: byName(map[string]leafKind{
			"identifier constant": plainName,
			"instance_variable class_variable global_variable simple_symbol": memberName,
		}),
		leafKinds: map[string]Kind{"constant": Constant, "instance_variable": Field, "class_variable": Field},
		scopes: byName(map[string]scopeKind{
			"method singleton_method":      funcScope,
			"block do_block lambda":        closureScope,
			"class module singleton_class": classScope,
		}),
		defs: defs(
			definition{Method, 0, "method.name singleton_method.name alias.name"},
			definition{Class, 0, "class.name"},
			definition{Module, 0, "module.name"},
			definition{Variable, once, "assignment.left operator_assignment.left exception_variable. for.pattern"},
			definition{Parameter, 0, "method_parameters. lambda_parameters. block_parameters. block_parameters.locals optional_parameter.name splat_parameter.name hash_splat_parameter.name keyword_parameter.name block_parameter.name"},
		),
		via: byEdge(map[string]part{
			"left_assignment_list. destructured_parameter. rest_assignment. setter.name scope_resolution.name": plainPart,
		}),
		members: edges("call.method scope_resolution.name"),
		calls:   edges("call.method"),
		rename: func(w *walker, o *occurrence) bool {
			if w.up(0).typ != "simple_symbol" {
				return true
			}
			if !w.isAttribute() {
				return false
			}
			o.text, o.Col, o.width = o.text[1:], o.Col+1, o.width-1
			return true
		},
		extra: func(w *walker, o *occurrence) rule {
			if w.up(0).typ == "simple_symbol" {
				return rule{Field, once}
			}
			return rule{}
		},
	}
}

// isAttribute reports whether the current symbol is an argument of attr_reader and its kin, which define methods.
func (w *walker) isAttribute() bool {
	if w.up(2).typ != "call" {
		return false
	}
	method := w.up(2).node.ChildByFieldName("method", w.lang)
	if method == nil {
		return false
	}
	switch method.Text(w.src) {
	case "attr_reader", "attr_writer", "attr_accessor":
		return true
	}
	return false
}

func phpGrammar() *grammar {
	properties := edges("property_element.name property_promotion_parameter.name scoped_property_access_expression.name")
	return &grammar{
		family: "php",
		pool:   pool(php.Language),
		names:  map[string]leafKind{"name": plainName, "variable_name": plainName},
		scopes: byName(map[string]scopeKind{
			"function_definition method_declaration anonymous_function arrow_function":                    funcScope,
			"class_declaration interface_declaration trait_declaration enum_declaration declaration_list": classScope,
		}),
		defs: defs(
			definition{Function, 0, "function_definition.name"},
			definition{Method, 0, "method_declaration.name"},
			definition{Class, 0, "class_declaration.name"},
			definition{Interface, 0, "interface_declaration.name"},
			definition{Trait, 0, "trait_declaration.name"},
			definition{Enum, 0, "enum_declaration.name"},
			definition{Constant, 0, "enum_case.name const_element."},
			definition{Field, 0, "property_element.name property_promotion_parameter.name"},
			definition{Parameter, 0, "simple_parameter.name variadic_parameter.name"},
			definition{Variable, once, "assignment_expression.left foreach_statement. catch_clause.name static_variable_declaration.name"},
			definition{Alias, 0, "namespace_use_clause.alias"},
		),
		via: byEdge(map[string]part{"pair. list_literal. by_ref.": plainPart}),
		members: edges("member_access_expression.name nullsafe_member_access_expression.name member_call_expression.name " +
			"nullsafe_member_call_expression.name scoped_call_expression.name scoped_property_access_expression.name"),
		calls: edges("function_call_expression.function member_call_expression.name nullsafe_member_call_expression.name scoped_call_expression.name"),
		types: edges("object_creation_expression. named_type. base_clause. class_interface_clause."),
		outer: set("global_declaration"),
		rename: func(w *walker, o *occurrence) bool {
			if w.up(0).typ != "variable_name" {
				return true
			}
			if o.text == "$this" {
				return false
			}
			if e := w.edgeAt(0); properties[e] {
				if e.parent == "property_promotion_parameter" {
					w.promoted(*o)
				}
				o.text, o.Col, o.width, o.leaf = o.text[1:], o.Col+1, o.width-1, memberName
			}
			return true
		},
	}
}

// promoted records a constructor parameter that is also a property: the body uses it with its dollar sign.
func (w *walker) promoted(o occurrence) {
	if w.scope.locals == nil {
		w.scope.locals = map[string]Kind{}
	}
	w.scope.locals[o.text] = Parameter
	o.kind, o.owner = Parameter, w.scope
	w.names = append(w.names, o)
}
